package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/boxer/contracts"
)

const root = "/api/v1/workspaces"
const base = root + "/{workspaceId}"
const flows = base + "/flows"
const flowPath = flows + "/{flowId}"
const deploymentPath = base + "/deployments/{deploymentId}"

type object = map[string]any
type problem struct {
	status int
	path   string
}

func (p problem) Error() string { return http.StatusText(p.status) }
func fail(status int) error     { return problem{status, ""} }
func invalid(path string) error { return problem{422, path} }

func reply(w http.ResponseWriter, status int, data any) error {
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(data)
}
func report(w http.ResponseWriter, err error) {
	p := problem{503, ""}
	if errors.Is(err, sql.ErrNoRows) {
		p.status = 404
	} else {
		errors.As(err, &p)
	}
	issues := []object{}
	if p.path != "" {
		issues = append(issues, object{"nodeId": "", "path": p.path, "code": "INVALID", "message": "欄位不符合合約"})
	}
	reply(w, p.status, object{"code": fmt.Sprintf("HTTP_%d", p.status), "message": p.Error(), "traceId": rand.Text(), "issues": issues})
}

type request struct {
	*http.Request
	actor, workspace, flow string
}

func (r request) decode(v any) error {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		return fail(400)
	}
	return nil
}

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var rank = map[string]int{"Viewer": 1, "Developer": 2, "Publisher": 3, "Admin": 4}

func (s *server) authorize(r *request, role string) error {
	auth := r.Header.Get("Authorization")
	if s.dev && auth == "" {
		r.actor = "local:demo"
	} else {
		token, ok := strings.CutPrefix(auth, "Bearer ")
		if !ok || token == "" {
			return fail(401)
		}
		err := s.db.QueryRowContext(r.Context(), `SELECT actor FROM sessions WHERE digest=$1 AND expires_at>now() AND actor<>'local:demo'`, contracts.PlanHash(token)).Scan(&r.actor)
		if errors.Is(err, sql.ErrNoRows) {
			return fail(401)
		}
		if err != nil {
			return err
		}
	}
	if role == "" {
		return nil
	}
	var actual string
	if err := s.db.QueryRowContext(r.Context(), "SELECT role FROM memberships WHERE workspace=$1 AND actor=$2", r.workspace, r.actor).Scan(&actual); err != nil {
		return err
	}
	if rank[actual] < rank[role] {
		return fail(403)
	}
	for _, key := range []string{"flowId", "deploymentId", "caseId"} {
		if key == "flowId" && strings.Contains(r.Pattern, compositionRoot+"/") {
			continue
		}
		if id := r.PathValue(key); id != "" && !uuid.MatchString(id) {
			return fail(404)
		}
	}
	return nil
}

func (s *server) routes() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern, role string, h func(http.ResponseWriter, request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			req.Body = http.MaxBytesReader(w, req.Body, 128<<10)
			r := request{req, "", req.PathValue("workspaceId"), req.PathValue("flowId")}
			if err := s.authorize(&r, role); err != nil {
				report(w, err)
				return
			}
			if err := h(w, r); err != nil {
				report(w, err)
			}
		})
	}
	handle("GET "+root, "", s.listWorkspaces)
	s.compositionRoutes(handle)
	s.catalogRoutes(handle)
	s.adoptionRoutes(handle)
	for _, method := range []string{"GET", "POST"} {
		handle(method+" "+flowPath+"/test-cases", "Developer", s.cases)
	}
	for _, method := range []string{"GET", "PUT", "DELETE"} {
		handle(method+" "+flowPath+"/test-cases/{caseId}", "Developer", s.cases)
	}
	handle("POST "+flowPath+"/tests", "Developer", s.testFlow)
	handle("GET "+flows, "Viewer", s.listFlows)
	handle("POST "+flows, "Developer", s.create)
	handle("GET "+flowPath+"/draft", "Viewer", s.edit)
	handle("PUT "+flowPath+"/draft", "Developer", s.edit)
	handle("GET "+flowPath+"/revisions", "Viewer", s.revisions)
	handle("POST "+flowPath+"/validate", "Developer", s.publish)
	handle("POST "+flowPath+"/deployments", "Publisher", s.publish)
	handle("POST "+flowPath+"/disable", "Publisher", s.disable)
	handle("GET "+flowPath, "Viewer", s.binding)
	handle("GET "+base+"/audit-events", "Admin", s.auditEvents)
	handle("GET "+deploymentPath, "Viewer", s.operation)
	handle("POST "+deploymentPath+"/reconcile", "Publisher", s.reconcile)
	return http.NewCrossOriginProtection().Handler(mux)
}

func (s *server) list(w http.ResponseWriter, r request, query string, args ...any) error {
	var data json.RawMessage
	err := s.db.QueryRowContext(r.Context(), "SELECT coalesce(json_agg(items),'[]') FROM ("+query+") items", args...).Scan(&data)
	if err != nil {
		return err
	}
	return reply(w, 200, data)
}
func (s *server) listWorkspaces(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT id,name,role FROM workspaces w JOIN memberships m ON w.id=m.workspace WHERE actor=$1 ORDER BY id`, r.actor)
}
func (s *server) listFlows(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT id AS "flowId",draft->>'name' AS name,active AS "activeRevision",disabled_revision AS "disabledRevision" FROM flows WHERE workspace=$1 ORDER BY name,id`, r.workspace)
}
func (s *server) revisions(w http.ResponseWriter, r request) error {
	var exists bool
	if err := s.db.QueryRowContext(r.Context(), "SELECT true FROM flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&exists); err != nil {
		return err
	}
	return s.list(w, r, `SELECT revision,hash AS "planHash" FROM revisions WHERE workspace=$1 AND flow=$2 ORDER BY revision DESC`, r.workspace, r.flow)
}

func (s *server) create(w http.ResponseWriter, r request) error {
	var body struct {
		Name    string
		Trigger trigger
	}
	if err := r.decode(&body); err != nil {
		return err
	}
	d := draft{Version: 1, Name: body.Name, Trigger: body.Trigger, Steps: []step{{ID: "customer", Ref: "customer"}, {ID: "policies", Ref: "policies"}}, Response: response{200, map[string]string{"X-Boxer-Test": "overview"}, map[string]string{"customer": "$customer", "policies": "$policies.items"}}}
	if r.workspace != "demo" {
		d.Steps = []step{}
		d.Response.Body = map[string]string{}
	}
	if !d.validEndpoint() {
		return invalid("trigger")
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	var id string
	if err = s.db.QueryRowContext(r.Context(), "INSERT INTO flows(workspace,draft,editor) VALUES ($1,$2,$3) RETURNING id", r.workspace, string(raw), r.actor).Scan(&id); err != nil {
		return err
	}
	return reply(w, 201, object{"flowId": id})
}

func etag(v int64) string { return fmt.Sprintf(`"%d"`, v) }
func (s *server) edit(w http.ResponseWriter, r request) error {
	var raw []byte
	var d draft
	if r.Method == "PUT" {
		match := r.Header.Get("If-Match")
		if match == "" {
			return fail(428)
		}
		if err := r.decode(&d); err != nil {
			return err
		}
		if match != etag(d.Version) {
			return fail(412)
		}
		if !d.validEndpoint() {
			return invalid("trigger")
		}
		d.Version++
		raw, err := json.Marshal(d)
		if err != nil {
			return err
		}
		result, err := s.db.ExecContext(r.Context(), `UPDATE flows SET draft=$3, editor=$4 WHERE workspace=$1 AND id=$2 AND (draft->>'draftVersion')::bigint=$5`, r.workspace, r.flow, string(raw), r.actor, d.Version-1)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			var exists bool
			if err = s.db.QueryRowContext(r.Context(), "SELECT true FROM flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&exists); err != nil {
				return err
			}
			return fail(412)
		}
	} else {
		if err := s.db.QueryRowContext(r.Context(), "SELECT draft FROM flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&raw); err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return err
		}
	}
	w.Header().Set("ETag", etag(d.Version))
	return reply(w, 200, d)
}
