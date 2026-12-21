package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/boxer/contracts"
	"github.com/boxer/contracts/composition"
	"github.com/boxer/server/kongadmin"
	"gopkg.in/yaml.v3"
)

const managedTarget = "kong"

func managedEnabled() bool { return os.Getenv("BOXER_COMPOSITION_KONG_ENABLED") == "1" }

func managedGraph(tx *sql.Tx, r request, f *composition.Document[composition.Flow], env *composition.Document[composition.Environment], artifact json.RawMessage, previousHash *string) (kongadmin.Graph, error) {
	var g kongadmin.Graph
	t := trigger{f.Spec.Endpoint.Method, os.Getenv("BOXER_COMPOSITION_KONG_HOST"), f.Spec.Endpoint.Path}
	if !managedEnabled() || r.actor == "local:demo" || f.Spec.Mode != "aggregate" || !(draft{Name: f.Metadata.Name, Trigger: t}).validEndpoint() || len(env.Spec.Services) == 0 || f.Spec.OnError.JQ != "" {
		return g, invalid("target")
	}
	if err := lockGraphServices(tx, r, f, env, t.Host); err != nil {
		return g, err
	}
	for _, node := range f.Spec.Nodes {
		if node.Type == "response" {
			if node.Status < 200 || node.Status >= 300 {
				return g, invalid("target")
			}
			g.ExpectedStatus = node.Status
		}
	}
	var err error
	g.Config, err = aggregateConfig(artifact)
	if err != nil {
		return g, err
	}
	g.Input = kongadmin.Input{Workspace: r.workspace, FlowID: "composition-" + r.flow, Method: t.Method, Path: t.Path, Host: t.Host}
	g.Destination, err = g.DestinationHash()
	if err != nil {
		return g, fail(503)
	}
	var destination, status string
	*previousHash = ""
	err = tx.QueryRow(`SELECT status,coalesce(route_id,''),coalesce(plugin_id,''),graph,destination,hash FROM composition_exports
 WHERE workspace=$1 AND flow=$2 AND target='kong' AND status NOT IN ('COMPENSATED','FAILED') ORDER BY revision DESC LIMIT 1`, r.workspace, r.flow).Scan(&status, &g.RouteID, &g.PluginID, &g.Previous, &destination, previousHash)
	if errors.Is(err, sql.ErrNoRows) {
		return g, nil
	}
	if err != nil {
		return g, err
	}
	g.Restore = status == "ISOLATED"
	if !g.Restore && status != "CP_ACCEPTED" || destination != g.Destination || g.RouteID == "" || g.PluginID == "" {
		return g, fail(409)
	}
	return g, nil
}

func lockGraphServices(tx *sql.Tx, r request, f *composition.Document[composition.Flow], env *composition.Document[composition.Environment], host string) error {
	// Shared operations need revocation coordination with the v1 dependency worker.
	// Until then only unambiguous, workspace-local operations are eligible.
	for _, n := range f.Spec.Nodes {
		if n.Type != "call" {
			continue
		}
		u, err := url.Parse(env.Spec.Services[n.Service].URL)
		if err != nil || u.Path != "" || u.Scheme != "https" && u.Hostname() != "127.0.0.1" || strings.EqualFold(u.Hostname(), host) {
			return invalid("service")
		}
		var mode, root, ref string
		err = tx.QueryRow(`SELECT s.mode,s.root,s.credential_ref FROM catalog_operations o JOIN catalog_services s ON (s.workspace,s.id)=(o.workspace,o.service)
 WHERE o.workspace=$1 AND o.service=$2 AND o.path=$3 FOR SHARE`, r.workspace, n.Service, n.Path).Scan(&mode, &root, &ref)
		if errors.Is(err, sql.ErrNoRows) {
			return invalid("service")
		}
		if err != nil {
			return err
		}
		if ref != "" || mode == "direct" && root != u.String() {
			return fail(409)
		}
	}
	return nil
}

func graphError(err error) error {
	if errors.Is(err, kongadmin.ErrDrift) {
		return fail(409)
	}
	if err != nil {
		return fail(503)
	}
	return nil
}

func graphHash(g kongadmin.Graph, environment string) string {
	return contracts.PlanHash(g.Destination + "\x00" + environment + "\x00" + string(g.Config))
}

// An interrupted request leaves a durable APPLYING fence. Do not blindly replay
// a write with an unconfirmed outcome, even after a process restart.
func (s *server) applyGraph(r request, job *deployment, g kongadmin.Graph, environment string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 20*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize overlapping v2 routes across flows in this workspace.
	if _, err = tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", r.workspace); err != nil {
		return err
	}
	var raw string
	err = tx.QueryRow(`SELECT e.yaml FROM composition_exports e JOIN composition_flows f ON (e.workspace,e.flow)=(f.workspace,f.id)
 WHERE e.workspace=$1 AND e.id=$2 AND e.version=f.version AND e.status='APPLYING' FOR UPDATE`, r.workspace, job.ID).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		err = fail(409)
	}
	if err == nil {
		err = authorizeComposition(tx, r)
	}
	if err == nil {
		f, e := composition.Parse[composition.Flow]("composition.yaml", []byte(raw))
		err = e
		if err == nil {
			env, current, e := s.compositionEnvironment(tx, r.workspace, f)
			if e != nil || current != environment || !managedEnabled() {
				err = fail(409)
			} else {
				err = lockGraphServices(tx, r, f, env, g.Host)
			}
		}
	}
	nodes := []kongadmin.Observation{}
	g.Evidence = &nodes
	out := kongadmin.Result{Status: "FAILED"}
	if err == nil {
		out, err = g.Apply(ctx)
		err = graphError(err)
	}
	data, _ := json.Marshal(nodes)
	job.Status = out.Status
	if _, e := tx.Exec(`UPDATE composition_exports SET status=$3,route_id=$4,plugin_id=$5,observations=$6 WHERE workspace=$1 AND id=$2`, r.workspace, job.ID, out.Status, out.RouteID, out.PluginID, string(data)); e != nil {
		return e
	}
	if e := tx.Commit(); e != nil {
		return e
	}
	return err
}

func aggregateConfig(artifact json.RawMessage) (json.RawMessage, error) {
	var files exportFiles
	var doc struct {
		Routes []struct {
			Plugins []struct{ Config map[string]any }
		}
	}
	if json.Unmarshal(artifact, &files) != nil || yaml.Unmarshal([]byte(files.Kong), &doc) != nil || len(doc.Routes) != 1 || len(doc.Routes[0].Plugins) != 1 {
		return nil, invalid("target")
	}
	return json.Marshal(doc.Routes[0].Plugins[0].Config)
}
