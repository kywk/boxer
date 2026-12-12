package main

import (
	"database/sql"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/boxer/contracts"
)

const (
	nestedA = "00000000-0000-4000-8000-000000000001"
	nestedB = "00000000-0000-4000-8000-000000000002"
	nestedC = "00000000-0000-4000-8000-000000000003"
	nestedD = "00000000-0000-4000-8000-000000000004"
)

func TestNestedGraph(t *testing.T) {
	entry := trigger{"GET", "api.test", "/a/{id}"}
	b := aggregateRevision{"local", nestedB, trigger{"GET", "api.test", "/b/{id}"}, true, nil}
	c := aggregateRevision{"local", nestedC, trigger{"GET", "api.test", "/c/{id}"}, true, nil}
	op := binding{URL: "https://api.test/b/{id}", Gateway: true, Provider: "local"}
	pending := b
	pending.active = false
	foreign := b
	foreign.workspace = "other"
	ambiguous := b
	ambiguous.flow = nestedC
	loop := b
	loop.entry.Host = "127.0.0.1"
	cycle := pending
	cycle.steps = []planStep{{URL: "https://api.test/a/{id}", NestedFlowID: nestedA}}
	pending.steps = []planStep{{URL: "https://api.test/c/{id}", NestedFlowID: nestedC}}
	incoming := aggregateRevision{"local", nestedD, trigger{"GET", "api.test", "/d/{id}"}, false, cycle.steps}
	unsigned := incoming
	unsigned.steps = []planStep{{URL: "https://api.test/a/42"}}
	for _, tc := range []struct {
		name      string
		binding   binding
		revisions []aggregateRevision
		want      string
	}{
		{"three levels", op, []aggregateRevision{b, pending, c}, nestedB},
		{"ordinary", op, nil, ""},
		{"pending only", op, []aggregateRevision{pending}, "deny"},
		{"pending cycle", op, []aggregateRevision{b, cycle}, "deny"},
		{"four levels through caller", op, []aggregateRevision{incoming, b, pending, c}, "deny"},
		{"unsigned caller", op, []aggregateRevision{unsigned}, "deny"},
		{"foreign", op, []aggregateRevision{foreign}, "deny"},
		{"ambiguous", op, []aggregateRevision{b, ambiguous}, "deny"},
		{"direct", binding{URL: op.URL, Provider: "local"}, []aggregateRevision{b}, "deny"},
		{"unknown provider", binding{URL: op.URL, Gateway: true}, []aggregateRevision{b}, "deny"},
		{"plaintext", binding{URL: "http://api.test/b/42", Gateway: true, Provider: "local"}, []aggregateRevision{b}, "deny"},
		{"partial", binding{URL: "https://api.test/{id}/42", Gateway: true, Provider: "local"}, []aggregateRevision{b}, "deny"},
		{"loopback", binding{URL: "http://127.0.0.1:8080/b/42", Gateway: true, Provider: "local"}, []aggregateRevision{loop}, nestedB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			approved := map[string]binding{"get": tc.binding}
			err := bindAggregates("local", nestedA, entry, approved, tc.revisions)
			if tc.want == "deny" {
				if err != invalid("steps.aggregate") {
					t.Fatal(err)
				}
			} else if err != nil || approved["get"].NestedFlowID != tc.want {
				t.Fatal(err, approved)
			}
		})
	}
}

func TestNestedDraft(t *testing.T) {
	r := request{Request: httptest.NewRequest("POST", "/", strings.NewReader(`{"steps":[{"id":"a","operationRef":"get","nestedFlowId":"`+nestedB+`"}]}`))}
	if r.decode(&draft{}) == nil {
		t.Fatal("caller supplied nestedFlowId")
	}
}

func TestNestedCatalog(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOXER_TEST_DATABASE_URL")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE SCHEMA nested_test; SET LOCAL search_path TO nested_test")
	exec(migration)
	exec(`INSERT INTO workspaces VALUES ('local','Local');
 INSERT INTO catalog_services VALUES ('local','api','API','gateway','','');
 INSERT INTO catalog_operations(workspace,service,id,path) VALUES ('local','api','get','/b/{id}'),('local','api','plain','/ordinary/{id}')`)
	exec(`INSERT INTO flows(workspace,id,draft,editor,active) VALUES ('local',$1,'{}','test',1)`, nestedB)
	exec(`INSERT INTO revisions(workspace,flow,revision,snapshot,plan,hash) VALUES ('local',$1,1,
 '{"trigger":{"method":"GET","host":"api.test","path":"/b/{id}"}}','{"steps":[]}','fixture')`, nestedB)
	s := server{gateway: "https://api.test"}
	t.Setenv("BOXER_GATEWAY_URL", s.gateway)
	d := draft{Name: "test", Trigger: trigger{"GET", "api.test", "/a/{id}"}, Steps: []step{{ID: "result", Ref: "get"}, {ID: "plain", Ref: "plain"}}, Response: response{200, nil, map[string]string{"data": "$result"}}}
	compile := func() (string, error) {
		plan, _, err := s.compileCatalog(tx, "local", nestedA, 1, d, nil)
		return plan, err
	}
	t.Setenv("BOXER_NESTING_ENABLED", "")
	if _, err = compile(); err != invalid("steps.aggregate") {
		t.Fatal(err)
	}
	t.Setenv("BOXER_NESTING_ENABLED", "1")
	plan, err := compile()
	// During rollout the older contract must reject the extra field.
	if _, supported := reflect.TypeFor[contracts.Step]().FieldByName("NestedFlowID"); !supported {
		if err != invalid("plan") {
			t.Fatal("old contract did not reject nested plan", err)
		}
		return
	}
	if err != nil || strings.Count(plan, "nestedFlowId") != 1 || !strings.Contains(plan, `"nestedFlowId":"`+nestedB+`"`) {
		t.Fatal(plan, err)
	}
	exec(`INSERT INTO revisions(workspace,flow,revision,snapshot,plan,hash)
 SELECT workspace,flow,2,snapshot,$1,'fixture' FROM revisions`, `{"steps":[{"url":"https://api.test/a/{id}","nestedFlowId":"`+nestedA+`"}]}`)
	exec(`INSERT INTO deployments(workspace,flow,revision,actor,idem,request_hash) VALUES ('local',$1,2,'test','test','fixture')`, nestedB)
	if _, err = compile(); err != invalid("steps.aggregate") {
		t.Fatal(err)
	}
}
