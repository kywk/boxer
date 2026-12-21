package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"

	"github.com/boxer/contracts"
	"github.com/boxer/contracts/composition"
	"github.com/boxer/server/kongadmin"
)

type flowHandler func(http.ResponseWriter, request) error

// Dispatch by server-owned registration, never by a client-supplied target.
func (s *server) forBinding(legacy, managed flowHandler) flowHandler {
	return func(w http.ResponseWriter, r request) error {
		var bound bool
		if err := s.db.QueryRowContext(r.Context(), "SELECT EXISTS(SELECT FROM managed_bindings WHERE workspace=$1 AND flow=$2)", r.workspace, r.flow).Scan(&bound); err != nil {
			return err
		}
		if !bound {
			if !uuid.MatchString(r.flow) {
				return fail(404)
			}
			return legacy(w, r)
		}
		if managed == nil || r.actor == "local:demo" {
			return fail(404)
		}
		return managed(w, r)
	}
}

func (s *server) managedFlows(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT id::text AS "flowId", to_jsonb(version) AS "draftVersion",
 (SELECT max(revision) FROM composition_exports WHERE target='kong-export' AND workspace=f.workspace AND flow=f.id) AS "exportedRevision",
 NULL AS "targetId",NULL::uuid AS "instanceId", NULL::uuid AS "routeId"
 FROM composition_flows f WHERE workspace=$1 AND $2='' AND NOT EXISTS(SELECT FROM managed_bindings WHERE workspace=$1 AND flow=f.id::text)
 UNION ALL SELECT b.flow,to_jsonb(d.version),NULL,b.target,b.instance,b.route FROM managed_bindings b
 LEFT JOIN managed_drafts d USING(workspace,flow)
 WHERE workspace=$1 AND ($2='' OR target=$2) AND $3<>'local:demo' ORDER BY 1`, r.workspace, r.URL.Query().Get("targetId"), r.actor)
}

func (s *server) managedRevisions(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT v.revision AS "revisionId",v.actor,v.recorded_at AS "recordedAt",
 j.id AS "deploymentId",j.status,j.target AS "targetId",p.evidence->>'artifactHash' AS "artifactHash",
 p.evidence->'input'->>'revisionId' AS "sourceRevision",p.evidence->'input'->>'draftVersion' AS "draftVersion"
 FROM managed_revisions v LEFT JOIN managed_jobs j USING(workspace,flow,revision)
 LEFT JOIN managed_previews p ON p.id=j.preview WHERE v.workspace=$1 AND v.flow=$2 ORDER BY v.recorded_at DESC`, r.workspace, r.flow)
}

type registration struct {
	flow, target, instance, route  string
	current, environment, policy   string
	source, suite, role            string
	root, topology, runtime, proof string
	baseline, restriction          string
	approved, nodes                []string
	remote, frozen, before         string
	base                           *composition.Document[composition.Flow]
	env                            *composition.Document[composition.Environment]
	dependencies                   string
	config                         object
}

func digest(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return contracts.PlanHash(string(b))
}

func (s *server) loadRegistration(tx *sql.Tx, r request, target, id string) (registration, error) {
	var b registration
	var approved, nodes []byte
	var active bool
	var bindingHash string
	err := tx.QueryRow(`SELECT b.flow,b.target,b.instance,b.route,b.current_revision,b.environment_version,b.policy_version,
 v.source_yaml,b.suite_yaml,b.approved_artifacts,m.role,t.admin_root,t.topology,t.runtime_version,t.write_proof,
 isfinite(t.proof_until) AND t.proof_until>clock_timestamp(),t.expected_nodes,jsonb_build_array(b,t)::text
 FROM managed_bindings b JOIN managed_targets t USING(workspace,target)
 JOIN managed_revisions v ON (v.workspace,v.flow,v.revision)=(b.workspace,b.flow,b.current_revision)
 JOIN memberships m ON m.workspace=b.workspace AND m.actor=$2
 WHERE b.workspace=$1 AND ($3='' OR b.target=$3) AND ($4='' OR b.instance::text=$4) AND ($5='' OR b.flow=$5)
 FOR SHARE OF b,t,m,v`, r.workspace, r.actor, target, id, r.flow).Scan(&b.flow, &b.target, &b.instance, &b.route, &b.current, &b.environment, &b.policy, &b.source, &b.suite, &approved, &b.role, &b.root, &b.topology, &b.runtime, &b.proof, &active, &nodes, &bindingHash)
	if err != nil {
		return b, err
	}
	if err = json.Unmarshal(approved, &b.approved); err != nil {
		return b, err
	}
	plugin, route, err := kongadmin.ReadBound(r.Context(), r.workspace, b.root, b.instance, b.route)
	if err != nil {
		return b, err
	}
	ref, _ := plugin["route"].(object)
	if plugin["id"] != b.instance || plugin["name"] != "boxer" || ref["id"] != b.route || route["id"] != b.route {
		return b, fail(404)
	}
	b.config, _ = plugin["config"].(object)
	b.baseline = digest([]any{bindingHash, b.source, plugin, route})
	switch {
	case plugin["service"] != nil || plugin["consumer"] != nil || plugin["consumer_group"] != nil || route["service"] != nil || plugin["enabled"] != true || b.config["mode"] != "aggregate" || b.config["plan"] != nil:
		b.restriction = "UNSUPPORTED_SCOPE"
	case b.topology != "traditional" || b.runtime == "":
		b.restriction = "TARGET_UNSUPPORTED"
	case !active || b.proof != "atomic" || json.Unmarshal(nodes, &b.nodes) != nil || !validInventory(b.nodes):
		b.restriction = "NO_WRITE_PROOF"
	case b.policy == "" || b.environment == "" || unsafeYAML(b.source, ""):
		b.restriction = "UNVERIFIED_SOURCE"
	}
	if b.restriction != "" {
		return b, nil
	}
	b.base, err = composition.Parse[composition.Flow]("current.yaml", []byte(b.source))
	if err != nil || b.base.Spec.Mode != "aggregate" || !reflect.DeepEqual(route["methods"], []any{b.base.Spec.Endpoint.Method}) {
		b.restriction = "INVALID_BASE"
		return b, nil
	}
	b.env, b.dependencies, err = s.compositionEnvironment(tx, r.workspace, b.base)
	if err != nil {
		var p problem
		var d *composition.Diagnostic
		if errors.As(err, &p) || errors.As(err, &d) {
			b.restriction = "DEPENDENCY_DENIED"
			return b, nil
		}
		return b, err
	}
	before, err := compiledConfig(b.base, b.env)
	b.remote = digest([]any{plugin, route})
	b.frozen = frozenBinding(plugin, route)
	normalizeOptional(b.config)
	b.before = digest(b.config)
	if err != nil || !reflect.DeepEqual(before, b.config) {
		b.restriction = "REMOTE_DRIFT"
	}
	return b, nil
}

// Only schema record fields may acquire implicit nulls. Never prune map
// entries (including services, inputs, headers and switch cases).
func normalizeOptional(config object) {
	drop := func(record object, keys string) {
		for _, key := range strings.Fields(keys) {
			if record[key] == nil {
				delete(record, key)
			}
		}
	}
	drop(config, "upstream method timeoutMs maxCalls maxConcurrent plan plan_hash")
	nodes, _ := config["nodes"].([]any)
	for _, raw := range nodes {
		node, _ := raw.(object)
		drop(node, "then else cases branches mode key service method path inputs after timeoutMs retry jq outputMode status headers")
		retry, _ := node["retry"].(object)
		drop(retry, "backoffMs exponential jitter safe")
	}
}

func (s *server) managedInstance(w http.ResponseWriter, r request) error {
	id := r.PathValue("id")
	if !uuid.MatchString(id) || r.actor == "local:demo" {
		return fail(404)
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	b, err := s.loadRegistration(tx, r, r.PathValue("targetId"), id)
	if err != nil {
		return err
	}
	caps, reasons := []string{"export"}, []string{}
	if b.restriction != "" {
		reasons = append(reasons, b.restriction)
	} else if rank[b.role] < 2 {
		reasons = append(reasons, "ROLE")
	} else {
		caps = append(caps, "draft", "validate")
		if blocked, err := managedBlocked(tx, r.workspace, b.flow); err != nil {
			return err
		} else if blocked {
			reasons = append(reasons, "DEPLOYMENT_PENDING")
		} else if rank[b.role] >= 3 {
			caps = append(caps, "publish")
		}
	}
	mode, _ := b.config["mode"].(string)
	if mode != "proxy" && mode != "aggregate" {
		mode = "unknown"
	}
	out := object{
		"targetId": b.target, "instanceId": id, "routeId": b.route, "flowId": b.flow,
		"baseline": b.baseline, "mode": mode, "baseRevision": b.current,
		"environmentVersion": b.environment, "capabilities": caps, "restrictions": reasons,
	}
	if !unsafeYAML(b.source, "") {
		out["sourceYaml"] = b.source
	}
	w.Header().Set("ETag", `"`+b.baseline+`"`)
	return reply(w, 200, out)
}

type managedSource struct {
	Source string `json:"sourceYaml"`
	Base   string `json:"baseRevision"`
}

func (s *server) managedDraft(w http.ResponseWriter, r request) error {
	var d managedSource
	var version string
	status := 200
	if r.Method == "PUT" {
		if r.decode(&d) != nil || d.Source == "" || d.Base == "" || unsafeYAML(d.Source, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			return invalid("draft")
		}
		match, none := r.Header.Values("If-Match"), r.Header.Values("If-None-Match")
		if len(match)+len(none) == 0 {
			return fail(428)
		}
		if len(match)+len(none) != 1 || len(none) == 1 && none[0] != "*" {
			return fail(412)
		}
		tx, err := s.db.BeginTx(r.Context(), nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		b, err := s.loadRegistration(tx, r, "", "")
		if err != nil {
			return err
		}
		if rank[b.role] < 2 || b.restriction != "" {
			return fail(403)
		}
		if d.Base != b.current {
			return fail(412)
		}
		version = rand.Text()
		query := `INSERT INTO managed_drafts(workspace,flow,version,base_revision,source_yaml,editor) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT DO NOTHING`
		args := []any{r.workspace, r.flow, version, d.Base, d.Source, r.actor}
		if len(match) == 1 {
			query = `UPDATE managed_drafts SET version=$3,base_revision=$4,source_yaml=$5,editor=$6 WHERE workspace=$1 AND flow=$2 AND '"'||version||'"'=$7`
			args = append(args, match[0])
		} else {
			status = 201
		}
		result, err := tx.Exec(query, args...)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return fail(412)
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	} else {
		if err := s.db.QueryRowContext(r.Context(), "SELECT source_yaml,base_revision,version FROM managed_drafts WHERE workspace=$1 AND flow=$2", r.workspace, r.flow).Scan(&d.Source, &d.Base, &version); err != nil {
			return err
		}
	}
	w.Header().Set("ETag", `"`+version+`"`)
	_, err := composition.Parse[composition.Flow]("composition.yaml", []byte(d.Source))
	return reply(w, status, object{"sourceYaml": d.Source, "draftVersion": version, "baseRevision": d.Base, "diagnostics": compositionIssues(err)})
}
