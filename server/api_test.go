package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
)

func TestApprovedPlan(t *testing.T) {
	const gateway = "http://gateway"
	t.Setenv("BOXER_GATEWAY_URL", gateway)
	d := draft{1, "Overview", trigger{"GET", "api.example.test", "/customers/{id}/overview"}, []step{{"customer", "customer"}, {"policies", "policies"}}, response{200, map[string]string{"X-Boxer-Test": "overview"}, map[string]string{"customer": "$customer", "policies": "$policies.items"}}}
	plan, err := d.compile("flow", 1, gateway)
	if err != nil || strings.Contains(plan, "trigger") || !strings.Contains(plan, `"url":"http://gateway/customers/{id}/policies"`) {
		t.Fatal(plan, err)
	}
	d.Steps[0].Ref = "unapproved"
	if _, err = d.compile("flow", 1, gateway); err == nil {
		t.Fatal("unapproved operation")
	}
}

func TestManagement(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOXER_TEST_DATABASE_URL for isolated PostgreSQL test")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	schema := "test_" + strings.ToLower(rand.Text())
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	ctx := context.Background()
	s := &server{db: db, gateway: "http://gateway"}
	t.Setenv("BOXER_GATEWAY_URL", s.gateway)
	h := s.routes()
	session := ""
	call := func(status int, method, path string, body any, header string) *httptest.ResponseRecorder {
		t.Helper()
		buf, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(method, path, strings.NewReader(string(buf)))
		if session != "" {
			req.Header.Set("Authorization", "Bearer "+session)
		}
		if method == "PUT" {
			req.Header.Set("If-Match", header)
		} else {
			req.Header.Set("Idempotency-Key", header)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d %s", method, path, w.Code, status, w.Body)
		}
		return w
	}
	read := func(w *httptest.ResponseRecorder, v any) {
		t.Helper()
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatal(err)
		}
	}
	call(401, "GET", root, nil, "")
	s.dev = true
	if err = s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	const base = root + "/demo"
	const flows = base + "/flows"
	call(200, "GET", root, nil, "")
	call(200, "GET", base+"/services", nil, "")
	exec("INSERT INTO workspaces VALUES ('private','Private')")
	call(404, "GET", root+"/private/flows", nil, "")
	data := object{"name": "Overview", "trigger": trigger{"GET", "api.example.test", "/customers/{id}/overview"}}
	var created struct{ FlowID string }
	read(call(201, "POST", flows, data, ""), &created)
	flow := flows + "/" + created.FlowID
	path := flow + "/draft"
	var d draft
	get := call(200, "GET", path, nil, "")
	read(get, &d)
	tag := get.Header().Get("ETag")
	call(428, "PUT", path, d, "")
	saved := call(200, "PUT", path, d, tag)
	call(412, "PUT", path, d, tag)
	read(saved, &d)
	if d.Version != 2 || saved.Header().Get("ETag") == tag {
		t.Fatal("version")
	}
	session = rand.Text()
	exec("INSERT INTO sessions VALUES ($1,'test',now()+interval '1 hour')", contracts.PlanHash(session))
	exec("INSERT INTO memberships VALUES ('demo','test','Viewer')")
	call(200, "GET", flows, nil, "")
	call(403, "PUT", path, d, etag(2))
	exec("UPDATE memberships SET role='Developer' WHERE actor='test'")
	call(200, "POST", flow+"/validate", object{"draftVersion": 2}, "")
	call(403, "POST", flow+"/deployments", nil, "")
	exec("UPDATE memberships SET role='Admin' WHERE actor='test'")
	call(200, "GET", path, nil, "")
	session = ""

	enqueue := func(source string, version int, active any, key string) string {
		t.Helper()
		var preview struct{ PlanHash string }
		read(call(200, "POST", flow+"/validate", object{source: version, "target": "kong"}, ""), &preview)
		body := object{source: version, "expectedActiveRevision": active, "planHash": preview.PlanHash}
		url := flow + "/deployments"
		w := call(202, "POST", url, body, key)
		loc := w.Header().Get("Location")
		if loc == "" || call(202, "POST", url, body, key).Header().Get("Location") != loc {
			t.Fatal("idempotency")
		}
		call(409, "POST", url, body, key+"-other")
		body["planHash"] = "changed"
		call(409, "POST", url, body, key)
		return loc
	}
	run := func(loc, status string) {
		t.Helper()
		if err := s.runOne(ctx); err != nil {
			t.Fatal(err)
		}
		var result deployment
		read(call(200, "GET", loc, nil, ""), &result)
		if result.Status != status {
			t.Fatalf("got %s want %s", result.Status, status)
		}
	}
	loc := enqueue("draftVersion", 2, nil, "first")
	var prev string
	calls := 0
	s.apply = func(ctx context.Context, in kongadmin.Input) (kongadmin.Result, error) {
		calls++
		if in.PreviousHash != prev || in.PlanHash != contracts.PlanHash(in.Plan) || in.FlowID != created.FlowID || in.Path != d.Trigger.Path {
			t.Fatal("binding mismatch")
		}
		if calls == 1 {
			return kongadmin.Result{RouteID: "route", PluginID: "plugin", Status: "UNKNOWN"}, errors.New("timeout")
		}
		if in.RouteID != "route" || in.PluginID != "plugin" {
			t.Fatal("lost binding")
		}
		if calls == 2 {
			return kongadmin.Result{RouteID: "route", PluginID: "plugin", Status: "PARTIAL"}, nil
		}
		var p contracts.Plan
		if err := json.Unmarshal([]byte(in.Plan), &p); err != nil {
			t.Fatal(err)
		}
		if (p.Revision == 2) != (p.Response.Headers["X-Boxer-Test"] == "second") {
			t.Fatal("snapshot mismatch")
		}
		prev = in.PlanHash
		return kongadmin.Result{RouteID: "route", PluginID: "plugin", Status: "ACTIVE"}, nil
	}
	run(loc, "UNKNOWN")
	call(202, "POST", loc+"/reconcile", nil, "")
	run(loc, "PARTIAL")
	call(202, "POST", loc+"/reconcile", nil, "")
	abandoned, err := s.claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	exec("UPDATE deployments SET lease_until=now()-interval '1 second'")
	run(loc, "ACTIVE")
	if err = s.finish(ctx, abandoned, kongadmin.Result{Status: "UNKNOWN"}); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("expired lease")
	}
	d.Response.Headers["X-Boxer-Test"] = "second"
	call(200, "PUT", path, d, etag(2))
	run(enqueue("draftVersion", 3, 1, "second"), "ACTIVE")
	run(enqueue("sourceRevision", 1, 2, "rollback"), "ACTIVE")
	read(call(200, "GET", path, nil, ""), &d)
	if d.Version != 3 || d.Response.Headers["X-Boxer-Test"] != "second" {
		t.Fatal("rollback changed draft")
	}
	var history []object
	read(call(200, "GET", flow+"/revisions", nil, ""), &history)
	if len(history) != 3 {
		t.Fatal("history")
	}
	loc = enqueue("draftVersion", 3, 3, "revoked")
	exec("DELETE FROM memberships WHERE actor='local:demo'")
	session = ""
	if err = s.runOne(ctx); err != nil {
		t.Fatal(err)
	}
	if calls != 5 {
		t.Fatal("revoked actor called Kong")
	}
	var status string
	if err = db.QueryRow("SELECT status FROM deployments WHERE id=$1", strings.TrimPrefix(loc, base+"/deployments/")).Scan(&status); err != nil || status != "FAILED" {
		t.Fatal(fmt.Sprint(status, err))
	}
}
