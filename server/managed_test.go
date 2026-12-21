package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/boxer/contracts"
	"github.com/boxer/contracts/composition"
)

func TestManagedControl(t *testing.T) {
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
	schema := "test_" + strings.ToLower(rand.Text())
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	s := &server{db: db, gateway: "http://gateway"}
	if err = s.migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO workspaces VALUES ('demo','Demo'),('other','Other')")
	for actor, role := range map[string]string{"alice": "Developer", "bob": "Publisher", "eve": "Viewer"} {
		exec("INSERT INTO memberships VALUES ('demo',$1,$2)", actor, role)
		exec("INSERT INTO sessions VALUES ($1,$2,now()+interval '1 hour')", contracts.PlanHash(actor), actor)
	}
	const id = "892c86f5-fef1-45fe-acf4-5ffb1db7f0d5"
	const route = "6df6b8aa-1d27-402b-85f2-610e7b2cc932"
	f, err := composition.Parse[composition.Flow]("current", []byte(sampleComposition))
	if err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	env, _, err := s.compositionEnvironment(tx, "demo", f)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	config, err := compiledConfig(f, env)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var writes int
	var mixed bool
	initial := digest(config)
	config["plan"] = nil
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if deployment, ok := strings.CutPrefix(r.URL.Path, "/boxer/atomic/"); ok {
			if r.Method == "POST" {
				writes++
				var update struct {
					Config     object
					RemoteHash string
					ExpiresAt  time.Time
				}
				plugin := object{"id": id, "name": "boxer", "enabled": true, "route": object{"id": route}, "config": config}
				if json.NewDecoder(r.Body).Decode(&update) != nil || update.RemoteHash != digest([]any{plugin, object{"id": route, "methods": []string{"GET"}}}) || !time.Now().Before(update.ExpiresAt) {
					t.Error("invalid CAS")
					return
				}
				config = update.Config
				if writes == 1 {
					panic(http.ErrAbortHandler)
				}
				json.NewEncoder(w).Encode(object{"deploymentId": deployment, "status": "ACCEPTED"})
				return
			}
			if r.Method != "GET" || r.URL.Query().Get("instanceId") != id || r.URL.Query().Get("routeId") != route {
				t.Error("unexpected verification")
			}
			canonical := object{}
			for key, value := range config {
				canonical[key] = value
			}
			normalizeOptional(canonical)
			hash := digest(canonical)
			second := hash
			if mixed {
				second = initial
			}
			json.NewEncoder(w).Encode(object{"nonce": r.URL.Query().Get("nonce"), "deploymentId": deployment, "instanceId": id, "routeId": route, "sealed": true, "nodes": []nodeProof{{"a", hash, time.Now(), true}, {"b", second, time.Now(), true}}})
			return
		}
		if r.Method != "GET" {
			t.Error("unexpected write")
		}
		switch r.URL.Path {
		case "/plugins/" + id:
			json.NewEncoder(w).Encode(object{"id": id, "name": "boxer", "enabled": true, "route": object{"id": route}, "config": config})
		case "/routes/" + route:
			json.NewEncoder(w).Encode(object{"id": route, "methods": []string{"GET"}})
		default:
			t.Errorf("unexpected %s", r.URL.Path)
		}
	}))
	defer admin.Close()
	t.Setenv("BOXER_KONG_ADMIN", admin.URL)
	t.Setenv("BOXER_KONG_TOKEN", "")
	exec("INSERT INTO managed_targets VALUES('demo','stage',$1,'traditional','v1','atomic',now()+interval '1 hour','[\"a\",\"b\"]')", admin.URL)
	exec("INSERT INTO managed_revisions(workspace,flow,revision,source_yaml,actor) VALUES('demo','offers','r1',$1,'bob')", sampleComposition)
	exec("INSERT INTO managed_bindings(workspace,flow,target,instance,route,current_revision,environment_version,policy_version) VALUES('demo','offers','stage',$1,$2,'r1','e1','p1')", id, route)
	const origin = "https://editor.test"
	h := (&identity{db: db, origin: origin}).middleware(s.routes())
	const root = compositionRoot + "/demo"
	const instance = root + "/targets/stage/instances/" + id
	const flow = root + "/flows/offers"
	const draft = flow + "/draft"
	call := func(status int, actor, method, path string, data any, tag string) object {
		t.Helper()
		raw, _ := json.Marshal(data)
		req := httptest.NewRequest(method, origin+path, strings.NewReader(string(raw)))
		req.AddCookie(&http.Cookie{Name: sessionName, Value: actor})
		req.Header.Set("Origin", origin)
		req.Header.Set("X-CSRF-Token", contracts.PlanHash("csrf:"+actor))
		switch tag {
		case "foreign":
			req.Header.Set("Origin", "https://other.test")
		case "missing":
			req.Header.Del("X-CSRF-Token")
		case "*":
			req.Header.Set("If-None-Match", tag)
		case "":
		default:
			req.Header.Set("If-Match", tag)
			req.Header.Set("Idempotency-Key", tag)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
		}
		var result object
		if strings.HasPrefix(w.Body.String(), "[") {
			return object{"list": w.Body.String()}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		result["location"] = w.Header().Get("Location")
		result["etag"] = w.Header().Get("ETag")
		return result
	}
	call(404, "alice", "GET", compositionRoot+"/other/flows/offers/draft", nil, "")
	if !strings.Contains(call(200, "eve", "GET", root+"/flows?targetId=stage", nil, "")["list"].(string), "offers") {
		t.Fatal("missing binding")
	}
	snap := call(200, "bob", "GET", instance, nil, "")
	if snap["etag"] != `"`+snap["baseline"].(string)+`"` {
		t.Fatal("baseline")
	}
	call(404, "bob", "GET", draft, nil, "")
	d := managedSource{"spec: [", "r1"}
	call(403, "eve", "PUT", draft, d, "*")
	call(403, "alice", "PUT", draft, d, "foreign")
	call(403, "alice", "PUT", draft, d, "missing")
	call(428, "alice", "PUT", draft, d, "")
	call(422, "alice", "PUT", draft, managedSource{"password: hidden", "r1"}, "*")
	first := call(201, "alice", "PUT", draft, d, "*")
	call(412, "bob", "PUT", draft, d, "*")
	tag := call(200, "bob", "GET", draft, nil, "")["etag"].(string)
	if first["etag"] != tag {
		t.Fatal("readback")
	}
	d.Source = strings.Replace(sampleComposition, "customers", "unknown", 1)
	saved := call(200, "alice", "PUT", draft, d, tag)
	call(412, "bob", "PUT", draft, d, tag)
	v := validationInput{"stage", snap["baseline"].(string), "e1", saved["draftVersion"].(string), ""}
	if bad := call(200, "alice", "POST", flow+"/validate", v, ""); bad["previewId"] != nil || bad["publishable"] != false {
		t.Fatal(bad)
	}
	d.Source = strings.Replace(sampleComposition, "status: 200", "status: 201", 1)
	v.Draft = call(200, "bob", "PUT", draft, d, saved["etag"].(string))["draftVersion"].(string)
	p := call(200, "bob", "POST", flow+"/validate", v, "")
	if p["publishable"] != true || len(p["diff"].([]any)) != 1 {
		t.Fatal(p)
	}
	const submit = flow + "/deployments"
	body := object{"previewId": p["previewId"], "reason": "release"}
	call(428, "bob", "POST", submit, body, "")
	step := func() {
		t.Helper()
		if err := s.managedStep(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
	}
	state := func(path, status string) {
		t.Helper()
		if got := call(200, "eve", "GET", path, nil, ""); got["status"] != status {
			t.Fatal(got)
		}
	}
	denied := call(202, "bob", "POST", submit, body, "denied")
	exec("UPDATE memberships SET role='Viewer' WHERE actor='bob'")
	step()
	state(denied["location"].(string), "FAILED")
	exec("UPDATE memberships SET role='Publisher' WHERE actor='bob'")
	// An abandoned durable claim must never replay, even when the remote
	// state still matches the baseline. Only sealed old evidence releases it.
	interrupted := call(202, "bob", "POST", submit, body, "crash")["location"].(string)
	exec("UPDATE managed_jobs SET status='APPLYING' WHERE status='QUEUED'")
	s = &server{db: db, gateway: "http://gateway"}
	h = (&identity{db: db, origin: origin}).middleware(s.routes())
	step()
	state(interrupted, "UNKNOWN")
	call(202, "bob", "POST", interrupted+"/reconcile", object{"reason": "inspect"}, "prior")
	step()
	state(interrupted, "FAILED")
	job := call(202, "bob", "POST", submit, body, "one")
	path := job["location"].(string)
	if call(202, "bob", "POST", submit, body, "one")["deploymentId"] != job["deploymentId"] {
		t.Fatal("retry")
	}
	call(409, "bob", "POST", submit, object{"previewId": p["previewId"], "reason": "changed"}, "one")
	step()
	state(path, "UNKNOWN")
	call(409, "bob", "POST", submit, body, "blocked")
	mu.Lock()
	mixed = true
	mu.Unlock()
	verify := func(key string) {
		call(202, "bob", "POST", path+"/reconcile", object{"reason": "verify"}, key)
		step()
	}
	verify("mixed")
	state(path, "PARTIAL")
	mu.Lock()
	mixed = false
	mu.Unlock()
	verify("complete")
	state(path, "ACTIVE")
	v.Baseline = call(200, "bob", "GET", instance, nil, "")["baseline"].(string)
	v.Revision = "r1"
	v.Draft = ""
	rollback := call(200, "bob", "POST", flow+"/validate", v, "")
	restored := call(202, "bob", "POST", submit, object{"previewId": rollback["previewId"], "reason": "restore"}, "two")["location"].(string)
	for _, status := range []string{"CP_ACCEPTED", "SYNCING", "ACTIVE"} {
		step()
		state(restored, status)
	}
	if call(200, "bob", "GET", draft, nil, "")["sourceYaml"] != d.Source {
		t.Fatal("draft changed")
	}
	mu.Lock()
	if writes != 2 || digest(config) != initial {
		t.Error("unexpected writes or failed restore")
	}
	mu.Unlock()
	exec("UPDATE memberships SET role='Admin' WHERE actor='bob'")
	if !strings.Contains(call(200, "bob", "GET", root+"/audit-events", nil, "")["list"].(string), "PARTIAL") {
		t.Fatal("audit")
	}
	call(200, "bob", "GET", flow+"/revisions", nil, "")
	v.Baseline = call(200, "bob", "GET", instance, nil, "")["baseline"].(string)
	v.Draft = "bad"
	exec("UPDATE managed_previews SET expires_at=now()")
	call(409, "bob", "POST", submit, body, "expired")
	v.Revision = "r1"
	call(422, "bob", "POST", flow+"/validate", v, "")
	v.Draft = ""
	call(200, "bob", "POST", flow+"/validate", v, "")
	exec("UPDATE managed_targets SET expected_nodes='[]'")
	if got := call(200, "bob", "GET", instance, nil, ""); len(got["capabilities"].([]any)) != 1 {
		t.Fatal(got)
	}
	exec(`UPDATE managed_targets SET expected_nodes='["a","b"]',proof_until=now()`)
	call(412, "bob", "POST", flow+"/validate", v, "")
	if result := call(200, "bob", "GET", instance, nil, ""); len(result["capabilities"].([]any)) != 1 {
		t.Fatal(result)
	}
	call(422, "bob", "POST", submit, object{"previewId": p["previewId"]}, "bad")
}

func TestManagedEvidence(t *testing.T) {
	now := time.Now()
	j := managedWork{expected: "new", previous: "old", nodes: []string{"a", "b"}}
	a := nodeProof{"a", "new", now, true}
	for _, other := range []nodeProof{a, {"b", "new", now, false}, {"b", "new", now.Add(-time.Minute), true}, {"b", "foreign", now, true}} {
		if status, _ := j.evaluate(now, now, "new", []nodeProof{a, other}); status != "UNKNOWN" {
			t.Fatal(status)
		}
	}
}
