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

func (s *server) compositionPublish(w http.ResponseWriter, r request) error {
	preview := strings.HasSuffix(r.Pattern, "/validate")
	var req exportRequest
	var submit struct{ PreviewID string }
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if preview {
		if err := r.decode(&req); err != nil {
			return err
		}
		if req.Target != exportTarget && !(req.Target == managedTarget && managedEnabled()) {
			return invalid("target")
		}
		if (req.Draft == nil) == (req.Source == nil) {
			return invalid("draftVersion")
		}
	} else {
		if err := r.decode(&submit); err != nil {
			return err
		}
		if !uuid.MatchString(submit.PreviewID) || key == "" || len(key) > 200 {
			return fail(400)
		}
	}
	key = contracts.PlanHash(key)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw string
	var version int64
	if err = tx.QueryRow("SELECT yaml,version FROM composition_flows WHERE workspace=$1 AND id=$2 FOR UPDATE", r.workspace, r.flow).Scan(&raw, &version); err != nil {
		return err
	}
	job := deployment{Flow: r.flow, Status: "EXPORTED"}
	var previousHash string
	if err = tx.QueryRow(`SELECT coalesce(revision,0)+1,coalesce(hash,'') FROM (VALUES(1)) seed
 LEFT JOIN (SELECT revision,hash FROM composition_exports WHERE workspace=$1 AND flow=$2 ORDER BY revision DESC LIMIT 1) latest ON true`, r.workspace, r.flow).Scan(&job.Revision, &previousHash); err != nil {
		return err
	}
	var expectedHash string
	if !preview {
		var prior string
		err = tx.QueryRow(`SELECT id,revision,preview,status FROM composition_exports WHERE workspace=$1 AND flow=$2 AND actor=$3 AND idem=$4`, r.workspace, r.flow, r.actor, key).Scan(&job.ID, &job.Revision, &prior, &job.Status)
		if err == nil {
			if prior != submit.PreviewID {
				return fail(409)
			}
			return exported(w, r, job)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(`SELECT source,environment,hash,target FROM composition_previews WHERE workspace=$1 AND flow=$2 AND id=$3 AND version=$4 AND revision=$5 AND expires_at>clock_timestamp()`, r.workspace, r.flow, submit.PreviewID, version, job.Revision).Scan(&req.Source, &req.Environment, &expectedHash, &req.Target)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(409)
		}
		if err != nil {
			return err
		}
	}
	managed := req.Target == managedTarget
	if req.Target != exportTarget && (!managed || !managedEnabled()) {
		return invalid("target")
	}
	if req.Draft != nil && *req.Draft != version {
		return fail(409)
	}
	if req.Source != nil {
		if err = tx.QueryRow("SELECT yaml FROM composition_exports WHERE workspace=$1 AND flow=$2 AND revision=$3", r.workspace, r.flow, *req.Source).Scan(&raw); err != nil {
			return err
		}
	}
	f, err := composition.Parse[composition.Flow]("composition.yaml", []byte(raw))
	if err != nil {
		return compositionInvalid(w, err)
	}
	env, environment, err := s.compositionEnvironment(tx, r.workspace, f)
	if err != nil {
		var d *composition.Diagnostic
		if errors.As(err, &d) {
			return compositionInvalid(w, err)
		}
		return err
	}
	if req.Environment != "" && req.Environment != environment {
		return fail(409)
	}
	artifact, err := renderExport(f, env)
	if err != nil {
		return err
	}
	hash := contracts.PlanHash(string(artifact))
	var graph kongadmin.Graph
	var config any
	affected := object{"route": f.Metadata.Name, "path": f.Spec.Endpoint.Path, "method": f.Spec.Endpoint.Method, "plugin": "boxer"}
	if !preview {
		if err = authorizeComposition(tx, r); err != nil {
			return err
		}
	}
	if managed {
		graph, err = managedGraph(tx, r, f, env, artifact, &previousHash)
		if err != nil {
			return err
		}
		if req.Source != nil {
			var same bool
			if err = tx.QueryRow("SELECT target='kong' AND status='CP_ACCEPTED' AND environment=$4 AND destination=$5 AND graph=$6::jsonb FROM composition_exports WHERE workspace=$1 AND flow=$2 AND revision=$3", r.workspace, r.flow, *req.Source, environment, graph.Destination, string(graph.Config)).Scan(&same); err != nil {
				return err
			}
			if !same {
				return fail(409)
			}
		}
		hash = graphHash(graph, environment)
		config = string(graph.Config)
		affected["host"] = graph.Host
		affected["route"] = graph.RouteName()
		job.Status = "APPLYING"
	}
	if !preview && hash != expectedHash {
		return fail(409)
	}
	if managed {
		if err = graphError(graph.Check(r.Context())); err != nil {
			return err
		}
	}
	if preview {
		if _, err = tx.Exec("DELETE FROM composition_previews WHERE workspace=$1 AND flow=$2 AND expires_at<=now()", r.workspace, r.flow); err != nil {
			return err
		}
		var expires string
		err = tx.QueryRow(`INSERT INTO composition_previews(workspace,flow,version,revision,source,environment,hash,target)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING id,expires_at`, r.workspace, r.flow, version, job.Revision, req.Source, environment, hash, req.Target).Scan(&submit.PreviewID, &expires)
		if err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return reply(w, 200, object{
			"previewId": submit.PreviewID, "expiresAt": expires, "revision": job.Revision,
			"sourceRevision": req.Source, "draftVersion": version, "environmentVersion": environment,
			"planHash": hash, "previousPlanHash": previousHash, "target": req.Target, "exportOnly": !managed,
			"diagnostics": []object{}, "affectedResources": []object{affected},
		})
	}
	err = tx.QueryRow(`INSERT INTO composition_exports(workspace,flow,revision,source,actor,idem,preview,yaml,version,environment,artifact,hash,target,status,graph,destination)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`, r.workspace, r.flow, job.Revision, req.Source, r.actor, key, submit.PreviewID, raw, version, environment, string(artifact), hash, req.Target, job.Status, config, graph.Destination).Scan(&job.ID)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if managed {
		if err = s.applyGraph(r, &job, graph, environment); err != nil {
			return err
		}
	}
	return exported(w, r, job)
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
