package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/boxer/contracts"
	"github.com/boxer/contracts/composition"
	"github.com/boxer/contracts/composition/konggen"
	"github.com/boxer/server/kongadmin"
	"gopkg.in/yaml.v3"
)

type exportFiles struct {
	Kong         string `json:"kong.yaml"`
	Dependencies string `json:"dependencies.yaml"`
}

func renderExport(f *composition.Document[composition.Flow], env *composition.Document[composition.Environment]) (json.RawMessage, error) {
	dir, err := os.MkdirTemp("", "boxer-export-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err = konggen.Write(dir, f, env); err != nil {
		// A validated flow can use features unsupported by the Kong target.
		// Preserve filesystem failures as server errors.
		var pathErr *os.PathError
		if !errors.As(err, &pathErr) {
			return nil, invalid("target")
		}
		return nil, err
	}
	kong, err := os.ReadFile(filepath.Join(dir, "kong.yaml"))
	if err != nil {
		return nil, err
	}
	deps, err := os.ReadFile(filepath.Join(dir, "dependencies.yaml"))
	if err != nil {
		return nil, err
	}
	return json.Marshal(exportFiles{string(kong), string(deps)})
}

// Only catalog operations can supply URLs. konggen cannot carry a credential
// profile, so never silently downgrade an authenticated service.
func (s *server) compositionEnvironment(tx *sql.Tx, workspace string, f *composition.Document[composition.Flow]) (*composition.Document[composition.Environment], string, error) {
	services := map[string]composition.Service{}
	var dependencies [][]string
	if len(f.Spec.Nodes) > 30 || !catalogID.MatchString(f.Metadata.Name) {
		return nil, "", invalid("spec")
	}
	for _, n := range f.Spec.Nodes {
		if n.Type != "call" {
			continue
		}
		var id, provider, mode, root, ref, grant string
		err := tx.QueryRow(`SELECT id,provider,mode,root,credential_ref,coalesce(grant_id::text,'')
 FROM (SELECT *,count(*) OVER () AS matches FROM catalog_visible
 WHERE consumer=$1 AND service=$2 AND path=$3) candidates WHERE matches=1`, workspace, n.Service, n.Path).Scan(&id, &provider, &mode, &root, &ref, &grant)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", invalid("spec.nodes." + n.ID + ".service")
		}
		if err != nil {
			return nil, "", err
		}
		if ref != "" || !(operation{id, n.Method, n.Path}).valid() {
			return nil, "", invalid("spec.nodes." + n.ID + ".service")
		}
		if grant != "" {
			var active bool
			err = tx.QueryRow("SELECT true FROM catalog_grants WHERE id=$1 AND status='ACTIVE' FOR SHARE", grant).Scan(&active)
			if errors.Is(err, sql.ErrNoRows) {
				return nil, "", fail(409)
			}
			if err != nil {
				return nil, "", err
			}
		}
		url, err := s.destination(mode, root, ref)
		if err != nil {
			return nil, "", err
		}
		if old, ok := services[n.Service]; ok && old.URL != url {
			return nil, "", invalid("service")
		}
		services[n.Service] = composition.Service{Provider: "url", URL: url}
		dependencies = append(dependencies, []string{provider, grant, id, mode, n.Service, n.Path, url})
	}
	raw, err := yaml.Marshal(object{"apiVersion": "boxer/v1", "kind": "Environment", "metadata": object{"name": "catalog"}, "spec": composition.Environment{Services: services}})
	if err != nil {
		return nil, "", err
	}
	env, err := composition.Parse[composition.Environment]("environment.yaml", raw)
	if err != nil {
		return nil, "", err
	}
	digest, _ := json.Marshal(dependencies)
	return env, contracts.PlanHash(string(digest)), composition.Validate(f, env, func(service, url string) bool { return url != "" && services[service].URL == url })
}

type exportRequest struct {
	Draft       *int64 `json:"draftVersion"`
	Source      *int64 `json:"sourceRevision"`
	Target      string `json:"target"`
	Environment string `json:"environmentVersion"`
}

type compositionPublication struct {
	preview        bool
	req            exportRequest
	key, previewID string

	raw                        string
	version                    int64
	job                        deployment
	previousHash, expectedHash string

	managed           bool
	environment, hash string
	artifact          json.RawMessage
	graph             kongadmin.Graph
	config            any
	affected          object
}

func (s *server) compositionPublish(w http.ResponseWriter, r request) error {
	var p compositionPublication
	if err := p.decode(r); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := p.lockFlow(tx, r); err != nil {
		return err
	}
	if !p.preview {
		replay, err := p.findExport(tx, r)
		if err != nil {
			return err
		}
		if replay {
			return exported(w, r, p.job)
		}
	}
	if err := p.loadSource(tx, r); err != nil {
		return err
	}
	f, err := composition.Parse[composition.Flow]("composition.yaml", []byte(p.raw))
	if err != nil {
		return compositionInvalid(w, err)
	}
	env, environmentVersion, err := s.compositionEnvironment(tx, r.workspace, f)
	if err != nil {
		var d *composition.Diagnostic
		if errors.As(err, &d) {
			return compositionInvalid(w, err)
		}
		return err
	}
	p.environment = environmentVersion
	if p.req.Environment != "" && p.req.Environment != p.environment {
		return fail(409)
	}
	p.artifact, err = renderExport(f, env)
	if err != nil {
		return err
	}
	if err := p.checkPlan(tx, r, f, env); err != nil {
		return err
	}
	if p.preview {
		return p.savePreview(w, tx, r)
	}
	if err := p.insertExport(tx, r); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if p.managed {
		if err = s.applyGraph(r, &p.job, p.graph, p.environment); err != nil {
			return err
		}
	}
	return exported(w, r, p.job)
}

func (p *compositionPublication) decode(r request) error {
	p.preview = strings.HasSuffix(r.Pattern, "/validate")
	var submit struct{ PreviewID string }
	p.key = strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if p.preview {
		if err := r.decode(&p.req); err != nil {
			return err
		}
		if p.req.Target != exportTarget && !(p.req.Target == managedTarget && managedEnabled()) {
			return invalid("target")
		}
		if (p.req.Draft == nil) == (p.req.Source == nil) {
			return invalid("draftVersion")
		}
	} else {
		if err := r.decode(&submit); err != nil {
			return err
		}
		if !uuid.MatchString(submit.PreviewID) || p.key == "" || len(p.key) > 200 {
			return fail(400)
		}
		p.previewID = submit.PreviewID
	}
	p.key = contracts.PlanHash(p.key)
	return nil
}

func (p *compositionPublication) lockFlow(tx *sql.Tx, r request) error {
	if err := tx.QueryRow("SELECT yaml,version FROM composition_flows WHERE workspace=$1 AND id=$2 FOR UPDATE", r.workspace, r.flow).Scan(&p.raw, &p.version); err != nil {
		return err
	}
	p.job = deployment{Flow: r.flow, Status: "EXPORTED"}
	if err := tx.QueryRow(`SELECT coalesce(revision,0)+1,coalesce(hash,'') FROM (VALUES(1)) seed
 LEFT JOIN (SELECT revision,hash FROM composition_exports WHERE workspace=$1 AND flow=$2 ORDER BY revision DESC LIMIT 1) latest ON true`, r.workspace, r.flow).Scan(&p.job.Revision, &p.previousHash); err != nil {
		return err
	}
	return nil
}

func (p *compositionPublication) findExport(tx *sql.Tx, r request) (bool, error) {
	var prior string
	err := tx.QueryRow(`SELECT id,revision,preview,status FROM composition_exports WHERE workspace=$1 AND flow=$2 AND actor=$3 AND idem=$4`, r.workspace, r.flow, r.actor, p.key).Scan(&p.job.ID, &p.job.Revision, &prior, &p.job.Status)
	if err == nil {
		if prior != p.previewID {
			return false, fail(409)
		}
		return true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	return false, nil
}

func (p *compositionPublication) loadSource(tx *sql.Tx, r request) error {
	if !p.preview {
		err := tx.QueryRow(`SELECT source,environment,hash,target FROM composition_previews WHERE workspace=$1 AND flow=$2 AND id=$3 AND version=$4 AND revision=$5 AND expires_at>clock_timestamp()`, r.workspace, r.flow, p.previewID, p.version, p.job.Revision).Scan(&p.req.Source, &p.req.Environment, &p.expectedHash, &p.req.Target)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(409)
		}
		if err != nil {
			return err
		}
	}
	p.managed = p.req.Target == managedTarget
	if p.req.Target != exportTarget && (!p.managed || !managedEnabled()) {
		return invalid("target")
	}
	if p.req.Draft != nil && *p.req.Draft != p.version {
		return fail(409)
	}
	if p.req.Source != nil {
		if err := tx.QueryRow("SELECT yaml FROM composition_exports WHERE workspace=$1 AND flow=$2 AND revision=$3", r.workspace, r.flow, *p.req.Source).Scan(&p.raw); err != nil {
			return err
		}
	}
	return nil
}

func (p *compositionPublication) checkPlan(tx *sql.Tx, r request, f *composition.Document[composition.Flow], env *composition.Document[composition.Environment]) error {
	p.hash = contracts.PlanHash(string(p.artifact))
	p.affected = object{"route": f.Metadata.Name, "path": f.Spec.Endpoint.Path, "method": f.Spec.Endpoint.Method, "plugin": "boxer"}
	if !p.preview {
		if err := authorizeComposition(tx, r); err != nil {
			return err
		}
	}
	if p.managed {
		var err error
		p.graph, err = managedGraph(tx, r, f, env, p.artifact, &p.previousHash)
		if err != nil {
			return err
		}
		if p.req.Source != nil {
			var same bool
			if err = tx.QueryRow("SELECT target='kong' AND status='CP_ACCEPTED' AND environment=$4 AND destination=$5 AND graph=$6::jsonb FROM composition_exports WHERE workspace=$1 AND flow=$2 AND revision=$3", r.workspace, r.flow, *p.req.Source, p.environment, p.graph.Destination, string(p.graph.Config)).Scan(&same); err != nil {
				return err
			}
			if !same {
				return fail(409)
			}
		}
		p.hash = graphHash(p.graph, p.environment)
		p.config = string(p.graph.Config)
		p.affected["host"] = p.graph.Host
		p.affected["route"] = p.graph.RouteName()
		p.job.Status = "APPLYING"
	}
	if !p.preview && p.hash != p.expectedHash {
		return fail(409)
	}
	if p.managed {
		if err := graphError(p.graph.Check(r.Context())); err != nil {
			return err
		}
	}
	return nil
}

func (p *compositionPublication) savePreview(w http.ResponseWriter, tx *sql.Tx, r request) error {
	if _, err := tx.Exec("DELETE FROM composition_previews WHERE workspace=$1 AND flow=$2 AND expires_at<=now()", r.workspace, r.flow); err != nil {
		return err
	}
	var expires string
	err := tx.QueryRow(`INSERT INTO composition_previews(workspace,flow,version,revision,source,environment,hash,target)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,expires_at`, r.workspace, r.flow, p.version, p.job.Revision, p.req.Source, p.environment, p.hash, p.req.Target).Scan(&p.previewID, &expires)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return reply(w, 200, object{
		"previewId": p.previewID, "expiresAt": expires, "revision": p.job.Revision,
		"sourceRevision": p.req.Source, "draftVersion": p.version, "environmentVersion": p.environment,
		"planHash": p.hash, "previousPlanHash": p.previousHash, "target": p.req.Target, "exportOnly": !p.managed,
		"diagnostics": []object{}, "affectedResources": []object{p.affected},
	})
}

func (p *compositionPublication) insertExport(tx *sql.Tx, r request) error {
	return tx.QueryRow(`INSERT INTO composition_exports(workspace,flow,revision,source,actor,idem,preview,yaml,version,environment,artifact,hash,target,status,graph,destination)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`, r.workspace, r.flow, p.job.Revision, p.req.Source, r.actor, p.key, p.previewID, p.raw, p.version, p.environment, string(p.artifact), p.hash, p.req.Target, p.job.Status, p.config, p.graph.Destination).Scan(&p.job.ID)
}

func exported(w http.ResponseWriter, r request, job deployment) error {
	w.Header().Set("Location", compositionRoot+"/"+r.workspace+"/deployments/"+job.ID)
	return reply(w, 201, job)
}

func (s *server) compositionJob(w http.ResponseWriter, r request) error {
	var data json.RawMessage
	err := s.db.QueryRowContext(r.Context(), `SELECT row_to_json(j) FROM (SELECT id AS "deploymentId",flow AS "flowId",revision,source AS "sourceRevision",hash AS "planHash",environment AS "environmentVersion", status,target,target='kong-export' AS "exportOnly",observations AS nodes,
 CASE WHEN target='kong' THEN CASE WHEN source IS NULL THEN 'PUBLISH' ELSE 'ROLLBACK' END WHEN source IS NULL THEN 'EXPORT' ELSE 'ROLLBACK_EXPORT' END AS operation,
 CASE WHEN target='kong-export' AND EXISTS (SELECT FROM memberships WHERE workspace=$1 AND actor=$3 AND role IN ('Publisher','Admin'))
 THEN artifact END AS artifact FROM composition_exports WHERE workspace=$1 AND id=$2) j`, r.workspace, r.PathValue("deploymentId"), r.actor).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) && r.actor != "local:demo" {
		return s.managedJob(w, r)
	}
	if err != nil {
		return err
	}
	return reply(w, 200, data)
}

func authorizeComposition(tx *sql.Tx, r request) error {
	var allowed bool
	if r.actor != "local:demo" {
		digest := contracts.PlanHash(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		err := tx.QueryRow("SELECT true FROM sessions WHERE actor=$1 AND digest=$2 AND expires_at>clock_timestamp() FOR SHARE", r.actor, digest).Scan(&allowed)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(401)
		}
		if err != nil {
			return err
		}
	}
	err := tx.QueryRow("SELECT true FROM memberships WHERE workspace=$1 AND actor=$2 AND role IN ('Publisher','Admin') FOR SHARE", r.workspace, r.actor).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(403)
	}
	if err != nil {
		return err
	}
	return nil
}
