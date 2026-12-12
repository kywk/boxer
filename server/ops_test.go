package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/boxer/server/kongadmin"
)

func TestOpsLifecycle(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("isolated PostgreSQL required")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	schema := "ops_" + strings.ToLower(rand.Text())
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	s := server{db: db, dev: true, gateway: "http://gateway"}
	ctx := context.Background()
	for range 2 {
		if err := s.migrate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO flows(workspace,draft,editor,active,route_id,plugin_id)
 VALUES('demo','{}','local:demo',1,'r','p');
 INSERT INTO revisions(workspace,flow,revision,snapshot,plan,hash) SELECT workspace,id,1,draft,'plan','hash' FROM flows`)
	var id string
	if err = db.QueryRow("SELECT id FROM flows").Scan(&id); err != nil {
		t.Fatal(err)
	}
	h := s.routes()
	call := func(code int, method, path, body, key string) string {
		t.Helper()
		req := httptest.NewRequest(method, root+"/demo"+path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	path := "/flows/" + id + "/disable"
	body := `{"expectedActiveRevision":1}`
	call(400, "POST", path, body, "")
	call(409, "POST", path, `{"expectedActiveRevision":2}`, "a")
	exec("UPDATE flows SET adoption_fingerprint='external'")
	call(409, "POST", path, body, "a")
	exec("UPDATE flows SET adoption_fingerprint=NULL")
	var job deployment
	if err = json.Unmarshal([]byte(call(202, "POST", path, body, "a")), &job); err != nil {
		t.Fatal(err)
	}
	call(409, "POST", path, body, "b")
	url := "/deployments/" + job.ID
	s.apply = func(_ context.Context, in kongadmin.Input) (kongadmin.Result, error) {
		if !in.Disable || in.PreviousHash != "hash" {
			t.Fatal(in.FlowID)
		}
		out := kongadmin.Result{RouteID: "r", PluginID: "p", Status: "DISABLED"}
		if err := in.Accepted(out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(call(200, "GET", url, "", ""), "SYNCING") {
			t.Fatal("sync")
		}
		*in.Evidence = []kongadmin.Observation{{Node: 1, Status: "ISOLATED"}}
		return out, nil
	}
	if err = s.runOne(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call(202, "POST", path, body, "a"), "DISABLED") || !strings.Contains(call(200, "GET", url, "", ""), "ISOLATED") {
		t.Fatal("outcome")
	}
	var disabled bool
	if err = db.QueryRow("SELECT active IS NULL AND disabled_revision=1 FROM flows").Scan(&disabled); err != nil || !disabled {
		t.Fatal(err)
	}
	call(403, "GET", "/audit-events", "", "")
	exec("UPDATE memberships SET role='Admin'")
	events := call(200, "GET", "/audit-events?flowId="+id+"&actor=local:demo", "", "")
	for _, v := range []string{"CP_ACCEPTED", "SYNCING", "DISABLED", "ISOLATED"} {
		if !strings.Contains(events, v) {
			t.Fatal(events)
		}
	}
}
