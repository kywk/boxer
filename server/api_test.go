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
	d := draft{Version: 1, Name: "Overview", Trigger: trigger{"GET", "api.example.test", "/customers/{id}/overview"}, Steps: []step{{ID: "customer", Ref: "customer"}, {ID: "policies", Ref: "policies"}}, Response: response{200, map[string]string{"X-Boxer-Test": "overview"}, map[string]string{"customer": "$customer", "policies": "$policies.items"}}}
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
	call(403, "GET", flow+"/test-cases", nil, "")
	exec("UPDATE memberships SET role='Developer' WHERE actor='test'")
	call(200, "POST", flow+"/validate", object{"draftVersion": 2}, "")
	cases := flow + "/test-cases"
	fixture := object{"name": "B01", "input": object{"id": "c1"}, "mocks": object{"customer": []object{{"status": 200, "body": object{"id": "c1"}}}}}
	var tc struct{ CaseID string }
	read(call(201, "POST", cases, fixture, ""), &tc)
	item := cases + "/" + tc.CaseID
	if !strings.Contains(call(200, "GET", cases, nil, "").Body.String(), tc.CaseID) {
		t.Fatal("missing case")
	}
	call(200, "GET", item, nil, "")
	call(404, "GET", flows+"/00000000-0000-0000-0000-000000000000/test-cases/"+tc.CaseID, nil, "")
	test := object{"caseId": tc.CaseID, "draftVersion": 1}
	call(409, "POST", flow+"/tests", test, "")
	test["draftVersion"] = 2
	test["mode"] = "live"
	call(422, "POST", flow+"/tests", test, "")
	delete(test, "mode")
	if !strings.Contains(call(422, "POST", flow+"/tests", test, "").Body.String(), "mocks.policies") {
		t.Fatal("missing fixture")
	}
	fixture["mocks"].(object)["policies"] = []object{{"status": 200, "body": object{"items": []string{"p1"}}}}
	call(200, "PUT", item, fixture, "")
	var result struct {
		Calls int
		Body  struct{ Policies []string }
	}
	read(call(200, "POST", flow+"/tests", test, ""), &result)
	if result.Calls != 2 || len(result.Body.Policies) != 1 || result.Body.Policies[0] != "p1" {
		t.Fatal(result)
	}
	call(200, "DELETE", item, nil, "")
	call(404, "POST", flow+"/tests", test, "")
	call(403, "POST", flow+"/deployments", nil, "")
	exec("UPDATE memberships SET role='Admin' WHERE actor='test'")
	// Exercise v2 with the same session and isolated schema.
	{
		t.Setenv("BOXER_COMPOSITION_KONG_ENABLED", "")
		const collection = compositionRoot + "/demo/flows"
		var item struct{ FlowID string }
		data := object{"yaml": sampleComposition}
		read(call(201, "POST", collection, data, ""), &item)
		f := collection + "/" + item.FlowID
		call(404, "GET", flows+"/"+item.FlowID+"/draft", nil, "")
		call(404, "GET", compositionRoot+"/private/flows/"+item.FlowID+"/draft", nil, "")
		call(422, "POST", f+"/validate", object{"draftVersion": 1, "target": "kong"}, "")
		validate := object{"draftVersion": 1, "target": exportTarget}
		// Composition allows call headers, but konggen rejects them.
		var unsupported struct{ FlowID string }
		withHeaders := strings.Replace(sampleComposition, "type: call", "type: call\n      headers: {Accept: application/json}", 1)
		read(call(201, "POST", collection, object{"yaml": withHeaders}, ""), &unsupported)
		rejected := call(422, "POST", collection+"/"+unsupported.FlowID+"/validate", validate, "")
		if !strings.Contains(rejected.Body.String(), `"path":"target"`) {
			t.Fatal(rejected.Body)
		}
		var preview struct{ PreviewID string }
		read(call(200, "POST", f+"/validate", validate, ""), &preview)
		submit := object{"previewId": preview.PreviewID}
		publish := f + "/deployments"
		exec("UPDATE memberships SET role='Developer' WHERE actor='test'")
		call(403, "POST", publish, submit, "first")
		exec("UPDATE memberships SET role='Admin' WHERE actor='test'")
		var first, again deployment
		result := call(201, "POST", publish, submit, "first")
		read(result, &first)
		read(call(201, "POST", publish, submit, "first"), &again)
		if first != again || first.Status != "EXPORTED" || first.Revision != 1 {
			t.Fatal(first, again)
		}
		call(409, "POST", publish, submit, "duplicate")
		call(200, "GET", result.Header().Get("Location"), nil, "")
		call(404, "GET", base+"/deployments/"+first.ID, nil, "")
		read(call(200, "POST", f+"/validate", validate, ""), &preview)
		draft := f + "/draft"
		edited := object{"yaml": strings.Replace(sampleComposition, "service: customers", "service: unknown", 1)}
		call(200, "PUT", draft, edited, etag(1))
		call(412, "PUT", draft, data, etag(1))
		call(409, "POST", publish, object{"previewId": preview.PreviewID}, "stale")
		call(422, "POST", f+"/validate", object{"draftVersion": 2, "target": exportTarget}, "")
		read(call(200, "POST", f+"/validate", object{"sourceRevision": 1, "target": exportTarget}, ""), &preview)
		submit["previewId"] = preview.PreviewID
		call(409, "POST", publish, submit, "first")
		read(call(201, "POST", publish, submit, "rollback"), &again)
		if again.Revision != 2 || !strings.Contains(call(200, "GET", draft, nil, "").Body.String(), "service: unknown") {
			t.Fatal("rollback overwrote draft")
		}
		if !strings.Contains(call(200, "GET", compositionRoot+"/demo/audit-events?deploymentId="+again.ID, nil, "").Body.String(), "ROLLBACK_EXPORT") {
			t.Fatal("missing export event")
		}
		t.Run("managed", func(t *testing.T) {

			original := s.gateway
			s.gateway = "https://gateway.example.test"
			defer func() { s.gateway = original }()
			t.Setenv("BOXER_COMPOSITION_KONG_ENABLED", "1")
			var managed struct{ FlowID string }
			read(call(201, "POST", collection, data, ""), &managed)
			path := collection + "/" + managed.FlowID
			validate := object{"target": "kong", "draftVersion": 1}
			submit := object{}
			refresh := func() {
				read(call(200, "POST", path+"/validate", validate, ""), &preview)
				submit["previewId"] = preview.PreviewID
			}
			publish := path + "/deployments"
			// A separate connection must see the committed fence during each write.
			observer, err := sql.Open("postgres", dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer observer.Close()
			observer.SetMaxOpenConns(1)
			if _, err = observer.Exec("SET search_path TO " + schema); err != nil {
				t.Fatal(err)
			}
			observe := func(flow string) func() {
				return func() {
					var fenced bool
					err := observer.QueryRow(`SELECT count(*)=1 AND NOT pg_try_advisory_xact_lock(hashtextextended('demo',0))
 FROM composition_exports WHERE workspace='demo' AND flow=$1 AND status='APPLYING'`, flow).Scan(&fenced)
					if err != nil || !fenced {
						t.Errorf("expected committed APPLYING under workspace lock: %v", err)
					}
				}
			}
			g := syntheticGraph(t, observe(managed.FlowID))
			audit := func(flow string, revision int64, status, plugin string, httpStatus int) deployment {
				t.Helper()
				var events []struct {
					deployment
					Actor, Operation string
					Nodes            []kongadmin.Observation
				}
				read(call(200, "GET", compositionRoot+"/demo/audit-events?flowId="+flow, nil, ""), &events)
				if int64(len(events)) != revision {
					t.Fatalf("flow %s: %d audit rows, want %d", flow, len(events), revision)
				}
				if revision == 0 {
					return deployment{}
				}
				e := events[0]
				if e.Flow != flow || e.Revision != revision || e.Actor != "test" || e.Operation != "PUBLISH" || e.Status != status {
					t.Fatalf("unexpected audit: %+v", e)
				}
				if httpStatus == 0 && len(e.Nodes) != 0 || httpStatus != 0 && (len(e.Nodes) != 1 || e.Nodes[0].Status != "OBSERVED" || e.Nodes[0].HTTP != httpStatus) {
					t.Fatalf("unexpected observations: %+v", e.Nodes)
				}
				route := "rid"
				if status == "FAILED" {
					route = ""
				}
				var ok bool
				err := db.QueryRow(`SELECT id=$1 AND status=$2 AND route_id=$3 AND plugin_id=$4 AND preview=$5
 FROM composition_exports WHERE workspace='demo' AND flow=$6 AND revision=$7`, e.ID, status, route, plugin, submit["previewId"], flow, revision).Scan(&ok)
				if err != nil || !ok {
					t.Fatalf("unexpected export for %+v: %v", e, err)
				}
				return e.deployment
			}
			refresh()
			exec("UPDATE composition_previews SET expires_at=now() WHERE id=$1", preview.PreviewID)
			call(409, "POST", publish, submit, "expired")
			refresh()
			exec("UPDATE memberships SET role='Developer' WHERE actor='test'")
			call(403, "POST", publish, submit, "managed")
			exec("UPDATE memberships SET role='Admin' WHERE actor='test'")
			t.Setenv("BOXER_COMPOSITION_KONG_ENABLED", "")
			call(422, "POST", publish, submit, "managed")
			t.Setenv("BOXER_COMPOSITION_KONG_ENABLED", "1")
			audit(managed.FlowID, 0, "", "", 0)
			g.expect(t)
			const patch = "PATCH /routes/rid"
			const put = "PUT /plugins/pid"
			const attach = "POST /routes/rid/plugins"
			g.unhealthy.Store(true)
			read(call(201, "POST", publish, submit, "isolate"), &first)
			g.expect(t, "POST /routes", attach, patch, "probe", patch)
			if first != audit(managed.FlowID, 1, "ISOLATED", "pid", 502) {
				t.Fatal(first)
			}
			g.unhealthy.Store(false)
			refresh()
			result := call(201, "POST", publish, submit, "managed")
			read(result, &first)
			read(call(201, "POST", publish, submit, "managed"), &again)
			g.expect(t, patch, "probe")
			if first != again || first != audit(managed.FlowID, 2, "CP_ACCEPTED", "pid", 200) {
				t.Fatal(first, again)
			}
			if !strings.Contains(call(200, "GET", result.Header().Get("Location"), nil, "").Body.String(), "OBSERVED") {
				t.Fatal("missing observation")
			}
			edited := strings.Replace(sampleComposition, "id: result", "id: changed", 1)
			call(200, "PUT", path+"/draft", object{"yaml": edited}, etag(1))
			validate["draftVersion"] = 2
			refresh()
			g.drift.Store(true)
			call(409, "POST", publish, submit, "update")
			g.expect(t)
			var count int
			if err := db.QueryRow("SELECT count(*) FROM composition_exports WHERE flow=$1", managed.FlowID).Scan(&count); err != nil || count != 2 {
				t.Fatal("drift changed exports", count, err)
			}
			g.drift.Store(false)
			call(201, "POST", publish, submit, "update")
			read(call(200, "POST", path+"/validate", object{"target": "kong", "sourceRevision": 2}, ""), &preview)
			submit["previewId"] = preview.PreviewID
			read(call(201, "POST", publish, submit, "restore"), &again)
			g.expect(t, put, "probe", put, "probe")
			if again.Revision != 4 || !strings.Contains(call(200, "GET", compositionRoot+"/demo/audit-events?deploymentId="+again.ID, nil, "").Body.String(), "ROLLBACK") {
				t.Fatal("missing rollback")
			}
			g.unhealthy.Store(true)
			refresh()
			read(call(201, "POST", publish, submit, "unhealthy"), &again)
			g.expect(t, put, "probe", put)
			if again != audit(managed.FlowID, 5, "COMPENSATED", "pid", 502) {
				t.Fatal(again)
			}
			refresh()
			// The candidate succeeds but restoring the previous plugin fails.
			g.failOnCall(3)
			call(503, "POST", publish, submit, "restore-fails")
			read(call(201, "POST", publish, submit, "restore-fails"), &again)
			if again != audit(managed.FlowID, 6, "UNKNOWN", "pid", 502) {
				t.Fatal(again)
			}
			call(409, "POST", path+"/validate", validate, "")
			g.expect(t, put, "probe", put)

			// A fresh route allows injection between staging and plugin creation.

			read(call(201, "POST", collection, data, ""), &managed)
			g = syntheticGraph(t, observe(managed.FlowID))
			path = collection + "/" + managed.FlowID
			publish = path + "/deployments"
			validate["draftVersion"] = 1
			refresh()
			// Revoke at commit so only the apply transaction sees the changed role.
			exec(`CREATE FUNCTION revoke_publish() RETURNS trigger LANGUAGE plpgsql AS $$
 BEGIN UPDATE memberships SET role='Developer' WHERE actor=NEW.actor AND workspace=NEW.workspace;
 RETURN NEW; END $$;
 CREATE CONSTRAINT TRIGGER revoke_publish AFTER INSERT ON composition_exports
 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION revoke_publish()`)
			call(403, "POST", publish, submit, "revoked")
			exec("DROP TRIGGER revoke_publish ON composition_exports")
			exec("UPDATE memberships SET role='Admin' WHERE actor='test'")
			audit(managed.FlowID, 1, "FAILED", "", 0)
			g.expect(t)

			refresh()
			g.failOnCall(2)
			call(503, "POST", publish, submit, "partial")
			read(call(201, "POST", publish, submit, "partial"), &again)
			if again != audit(managed.FlowID, 2, "UNKNOWN", "", 0) {
				t.Fatal(again)
			}
			call(409, "POST", path+"/validate", validate, "")
			g.expect(t, "POST /routes", attach)
		})

	}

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
	var parent struct{ FlowID string }
	read(call(201, "POST", flows, data, ""), &parent)
	parentURL := flows + "/" + parent.FlowID
	var parentDraft draft
	read(call(200, "GET", parentURL+"/draft", nil, ""), &parentDraft)
	parentDraft.Steps = []step{}
	parentDraft.Response.Body = map[string]string{"items": "$policies"}
	include := func(id string, rev int) {
		parentDraft.Program, _ = json.Marshal([]object{{"op": "include", "flowId": id, "revision": rev}})
		read(call(200, "PUT", parentURL+"/draft", parentDraft, etag(parentDraft.Version)), &parentDraft)
	}
	include(parent.FlowID, 1)
	call(422, "POST", parentURL+"/validate", object{"draftVersion": 2}, "")
	include(created.FlowID, 99)
	call(422, "POST", parentURL+"/validate", object{"draftVersion": 3}, "")
	include(created.FlowID, 1)
	if programContract() {
		var preview struct{ PlanHash string }
		read(call(200, "POST", parentURL+"/validate", object{"draftVersion": 4}, ""), &preview)
		call(202, "POST", parentURL+"/deployments", object{"draftVersion": 4, "expectedActiveRevision": nil, "planHash": preview.PlanHash}, "include")
		original := s.apply
		applied := false
		s.apply = func(_ context.Context, in kongadmin.Input) (kongadmin.Result, error) {
			applied = true
			if strings.Contains(in.Plan, "include") || !strings.Contains(in.Plan, "_sub0_policies") || !strings.Contains(in.Plan, "$_sub0_policies.items") {
				t.Fatal(in.Plan)
			}
			return kongadmin.Result{RouteID: "parent-route", PluginID: "parent-plugin", Status: "ACTIVE"}, nil
		}
		if err = s.runOne(ctx); err != nil || !applied {
			t.Fatal("worker did not expand", err)
		}
		s.apply = original
	} else {
		call(422, "POST", parentURL+"/validate", object{"draftVersion": 4}, "")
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
