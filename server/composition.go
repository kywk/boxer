package main

import (
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/boxer/contracts/composition"
	"gopkg.in/yaml.v3"
)

const compositionRoot = "/api/v2/workspaces"
const exportTarget = "kong-export"

func (s *server) compositionRoutes(handle func(string, string, func(http.ResponseWriter, request) error)) {
	const scope = compositionRoot + "/{workspaceId}"
	const collection = scope + "/flows"
	const one = collection + "/{flowId}"
	handle("GET "+compositionRoot, "", s.listWorkspaces)
	handle("GET "+collection, "Viewer", s.managedFlows)
	handle("GET "+scope+"/targets/{targetId}/instances/{id}", "Viewer", s.managedInstance)
	handle("POST "+collection, "Developer", s.compositionDraft)
	handle("GET "+one, "Viewer", s.forBinding(s.compositionDraft, nil))
	handle("GET "+one+"/draft", "Viewer", s.forBinding(s.compositionDraft, s.managedDraft))
	handle("PUT "+one+"/draft", "Developer", s.forBinding(s.compositionDraft, s.managedDraft))
	handle("GET "+one+"/revisions", "Viewer", s.forBinding(func(w http.ResponseWriter, r request) error {
		var exists bool
		if err := s.db.QueryRowContext(r.Context(), "SELECT true FROM composition_flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&exists); err != nil {
			return err
		}
		return s.list(w, r, `SELECT revision,source AS "sourceRevision",hash AS "planHash",id AS "deploymentId",status,target FROM composition_exports WHERE workspace=$1 AND flow=$2 ORDER BY revision DESC`, r.workspace, r.flow)
	}, s.managedRevisions))
	handle("POST "+one+"/validate", "Developer", s.forBinding(s.compositionPublish, s.managedValidate))
	handle("POST "+one+"/deployments", "Publisher", s.forBinding(s.compositionPublish, s.managedSubmit))
	handle("GET "+scope+"/deployments/{deploymentId}", "Viewer", s.compositionJob)
	handle("POST "+scope+"/deployments/{deploymentId}/reconcile", "Publisher", s.managedSubmit)
	handle("GET "+scope+"/audit-events", "Admin", s.auditEvents)
}

// Scan the original (including comments and incomplete drafts) and decoded
// scalars so quoting and YAML escapes cannot conceal credential fields.
var credentialPattern = regexp.MustCompile(`(?i)\b(bearer|basic)\s+\S+|\b(authorization|cookie|password|secret|token|access[-_]?token|refresh[-_]?token|api[-_]?key|client[-_]?secret|kong-admin-token)\b|https?://[^/\s]+@|eyJ[\w-]+\.[\w-]+\.[\w-]+|-----BEGIN .*PRIVATE KEY|gh[pousr]_[a-z0-9]{20,}|github_pat_|sk-[a-z0-9_-]{20,}|xox[baprs]-`)

func unsafeYAML(raw, session string) bool {
	sensitive := func(value string) bool {
		return credentialPattern.MatchString(value) || session != "" && strings.Contains(value, session)
	}
	if strings.ContainsRune(raw, 0) || sensitive(raw) {
		return true
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(raw), &doc) != nil {
		return false
	}
	var unsafe func(*yaml.Node) bool
	unsafe = func(n *yaml.Node) bool {
		if sensitive(n.Value) {
			return true
		}
		for _, c := range n.Content {
			if unsafe(c) {
				return true
			}
		}
		return false
	}
	return unsafe(&doc)
}

func compositionIssues(err error) []object {
	if err == nil {
		return []object{}
	}
	issue := object{"code": "INVALID", "path": "yaml", "message": "請檢查 Composition YAML 格式", "target": exportTarget}
	var d *composition.Diagnostic
	if errors.As(err, &d) {
		issue["line"], issue["column"], issue["nodeId"], issue["path"] = d.Line, d.Column, d.Node, d.Field
		issue["message"] = d.Reason
	}
	return []object{issue}
}

func (s *server) compositionDraft(w http.ResponseWriter, r request) error {
	var body struct{ YAML *string }
	var version int64
	ctx := r.Context()
	status := 200
	if r.Method == "POST" || r.Method == "PUT" {
		if err := r.decode(&body); err != nil {
			return err
		}
		if body.YAML == nil || unsafeYAML(*body.YAML, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			return invalid("yaml")
		}
	}
	var err error
	switch r.Method {
	case "POST":
		status = 201
		err = s.db.QueryRowContext(ctx, `INSERT INTO composition_flows(workspace,yaml,editor) VALUES($1,$2,$3) RETURNING id,version`, r.workspace, *body.YAML, r.actor).Scan(&r.flow, &version)
	case "PUT":
		match := r.Header.Get("If-Match")
		if match == "" {
			return fail(428)
		}
		v, e := strconv.ParseInt(strings.Trim(match, `"`), 10, 64)
		if e != nil || match != etag(v) {
			return fail(412)
		}
		err = s.db.QueryRowContext(ctx, `UPDATE composition_flows SET yaml=$3,editor=$4,version=version+1 WHERE workspace=$1 AND id=$2 AND version=$5 RETURNING version`, r.workspace, r.flow, *body.YAML, r.actor, v).Scan(&version)
		if errors.Is(err, sql.ErrNoRows) {
			if err = s.db.QueryRowContext(ctx, "SELECT version FROM composition_flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&version); err != nil {
				return err
			}
			w.Header().Set("ETag", etag(version))
			return fail(412)
		}
	default:
		err = s.db.QueryRowContext(ctx, "SELECT yaml,version FROM composition_flows WHERE workspace=$1 AND id=$2", r.workspace, r.flow).Scan(&body.YAML, &version)
	}
	if err != nil {
		return err
	}
	w.Header().Set("ETag", etag(version))
	_, err = composition.Parse[composition.Flow]("composition.yaml", []byte(*body.YAML))
	return reply(w, status, object{"flowId": r.flow, "draftVersion": version, "yaml": *body.YAML, "diagnostics": compositionIssues(err)})
}

func compositionInvalid(w http.ResponseWriter, err error) error {
	return reply(w, 422, object{"code": "INVALID_COMPOSITION", "traceId": rand.Text(), "issues": compositionIssues(err)})
}
