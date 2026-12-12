package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
)

func TestAdoption(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	schema := "adopt_" + strings.ToLower(rand.Text())
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	s := server{db: db, dev: true}
	ctx := context.Background()
	if err = s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var flow string
	if err = db.QueryRow(`INSERT INTO flows(workspace,draft,editor) VALUES ('demo',
 '{"name":"Test","trigger":{"method":"GET","host":"api.test","path":"/items/{id}"}}','local:demo') RETURNING id`).Scan(&flow); err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"planVersion":1,"flowId":%q,"revision":1}`, flow)
	hash := contracts.PlanHash(plan)
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /routes":
			fmt.Fprint(w, `{"data":[{"id":"r","name":"original","hosts":["api.test"],"methods":["GET"],"paths":["~/items/(?<id>[^/]+)$"],"protocols":["http","https"]}]}`)
		case "GET /plugins":
			fmt.Fprintf(w, `{"data":[{"id":"p","name":"boxer","route":{"id":"r"},"enabled":true,"protocols":["http","https"],"config":{"plan":%q,"plan_hash":%q}}]}`, plan, hash)
		default:
			t.Error("unexpected Kong write or request")
		}
	}))
	defer admin.Close()
	t.Setenv("BOXER_KONG_ADMIN", admin.URL)
	t.Setenv("BOXER_KONG_PROBES", "")
	t.Setenv("BOXER_KONG_TOKEN", "")
	mux := http.NewServeMux()
	s.adoptionRoutes(func(pattern, role string, h func(http.ResponseWriter, request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, req *http.Request) {
			r := request{Request: req, workspace: "demo"}
			if err := s.authorize(&r, role); err != nil {
				report(w, err)
				return
			}
			if err := h(w, r); err != nil {
				report(w, err)
			}
		})
	})
	call := func(status int, method, path string, body any) routeView {
		t.Helper()
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, root+"/demo/"+path, strings.NewReader(string(b))))
		if w.Code != status || strings.Contains(w.Body.String(), "planVersion") {
			t.Fatal(w.Code, w.Body.String())
		}
		var v routeView
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	instance := func() routeView { return call(200, "GET", "instances/p", nil) }
	if v := instance(); !v.ReadOnly || v.Adoptable || v.Fingerprint != "" {
		t.Fatal(v)
	}
	call(404, "GET", "instances/other", nil)
	exec(`INSERT INTO revisions(workspace,flow,revision,snapshot,plan,hash) SELECT workspace,id,1,draft,$1,$2 FROM flows`, plan, hash)
	exec("UPDATE flows SET active=1")
	v := instance()
	if !v.Adoptable || v.Flow != flow || v.Fingerprint == "" {
		t.Fatal(v)
	}
	body := object{"flowId": flow, "routeId": "r", "fingerprint": v.Fingerprint}
	call(422, "POST", "adoptions", body)
	body["confirm"] = true
	exec("UPDATE memberships SET role='Viewer'")
	call(403, "POST", "adoptions", body)
	exec("UPDATE memberships SET role='Publisher'")
	exec("UPDATE flows SET active=NULL")
	call(409, "POST", "adoptions", body)
	exec("UPDATE flows SET active=1")
	call(200, "POST", "adoptions", body)
	call(409, "POST", "adoptions", body)
	if v = instance(); v.Flow != flow || v.Adoptable || v.ReadOnly {
		t.Fatal(v)
	}
	s.apply = kongadmin.Apply
	out, err := s.applyWithAdoption(ctx, kongadmin.Input{Workspace: "demo", FlowID: flow, Method: "GET", Host: "api.test", Path: "/items/{id}", RouteID: "r", PluginID: "p", Plan: plan, PlanHash: hash, PreviousHash: hash})
	if err != nil || out.PluginID != "p" {
		t.Fatal(out, err)
	}
}
