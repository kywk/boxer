package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// Keep the original D2 unit fixture independent of PostgreSQL.
func (d draft) compile(flow string, rev int64, gateway string) (string, error) {
	return d.buildPlan(flow, rev, map[string]binding{
		"customer": {URL: gateway + "/customers/{id}"},
		"policies": {URL: gateway + "/customers/{id}/policies"},
	})
}

func TestCatalogPlan(t *testing.T) {
	t.Setenv("BOXER_GATEWAY_URL", "http://gateway")
	d := draft{Version: 1, Name: "Test", Trigger: trigger{"GET", "test.example", "/view/{id}"}, Steps: []step{{ID: "b", Ref: "policies"}, {ID: "_a", Ref: "customer"}}, Response: response{200, nil, map[string]string{"item": "$_a.detail.name", "data": "$b"}}}
	if _, err := d.compile("x", 1, "http://gateway"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"b", "2bad", "bad-name", strings.Repeat("a", 65)} {
		d.Steps[1].ID = id
		d.Response.Body["item"] = "$" + id
		if _, err := d.compile("x", 1, "http://gateway"); err == nil {
			t.Fatal(id)
		}
	}
}

func TestCatalogPolicy(t *testing.T) {
	s := server{gateway: "https://gateway"}
	t.Setenv("BOXER_DIRECT_ROOTS", "https://example.test/v1")
	t.Setenv("BOXER_TEST_VALUE", "")
	for _, kind := range []string{"api-key", "basic", "oauth2", "mtls"} {
		raw := `[{"id":"key","name":"Key","type":"` + kind + `","root":"https://example.test/v1","secretRef":"BOXER_TEST_VALUE"}]`
		t.Setenv("BOXER_CREDENTIAL_PROFILES", raw)
		if _, err := s.destination("direct", "https://example.test/v1", "key"); err != nil {
			t.Fatal(kind, err)
		}
		if _, err := s.destination("gateway", "", "key"); err == nil {
			t.Fatal(kind, "wrong root")
		}
		t.Setenv("BOXER_CREDENTIAL_PROFILES", strings.Replace(raw, "BOXER_TEST_VALUE", "bad-ref", 1))
		if _, err := s.destination("direct", "https://example.test/v1", "key"); err == nil {
			t.Fatal(kind, "invalid reference")
		}
		t.Setenv("BOXER_CREDENTIAL_PROFILES", strings.Replace(raw, "https://example.test/v1", "http://gateway", 1))
		if _, err := (&server{gateway: "http://gateway"}).destination("gateway", "", "key"); err == nil {
			t.Fatal(kind, "plaintext")
		}
	}
	for _, path := range []string{"/a/../x", "//x", "/a?b", "/a/{id}/{id}", "/%2f", "/a#b"} {
		if (operation{"op", "GET", path}).valid() {
			t.Fatal(path)
		}
	}
	if _, err := s.destination("direct", "https://example.test/v10", ""); err == nil {
		t.Fatal("prefix")
	}
}

func TestCatalogSharing(t *testing.T) {
	dsn := os.Getenv("BOXER_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set BOXER_TEST_DATABASE_URL")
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
	schema := "catalog_" + strings.ToLower(rand.Text())
	exec("CREATE SCHEMA " + schema)
	defer exec("DROP SCHEMA " + schema + " CASCADE")
	exec("SET search_path TO " + schema)
	ctx := context.Background()
	s := server{db: db, dev: true, gateway: "http://gateway"}
	t.Setenv("BOXER_GATEWAY_URL", s.gateway)
	s.apply = func(context.Context, kongadmin.Input) (kongadmin.Result, error) {
		t.Fatal("revoked call")
		return kongadmin.Result{}, nil
	}
	if err = s.migrate(ctx); err != nil {
		t.Fatal(err)
	}
	session := rand.Text()
	exec("INSERT INTO sessions VALUES ($1,'admin',now()+interval '1 hour')", contracts.PlanHash(session))
	exec("INSERT INTO workspaces VALUES ('crm','CRM')")
	exec("INSERT INTO memberships VALUES ('crm','admin','Admin')")
	h := s.routes()
	call := func(code int, method, path string, body any) object {
		t.Helper()
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, root+path, strings.NewReader(string(raw)))
		if strings.HasPrefix(path, "/crm/") {
			req.Header.Set("Authorization", "Bearer "+session)
		}
		req.Header.Set("Idempotency-Key", "publish")
		req.Header.Set("If-Match", etag(1))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s got %d want %d %s", path, w.Code, code, w.Body)
		}
		var data object
		if strings.HasPrefix(w.Body.String(), "[") {
			return object{"list": w.Body.String()}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	svc := object{"id": "orders", "name": "Orders", "mode": "gateway"}
	call(403, "POST", "/demo/services", svc)
	call(201, "POST", "/crm/services", svc)
	call(201, "POST", "/crm/services/orders/operations", operation{"hidden", "GET", "/hidden"})
	var imp object
	if err = json.Unmarshal([]byte(`{"apply":false,"spec":{"openapi":"3.1.0","servers":[{"url":"https://ignored.example"}],"paths":{"/orders/{id}":{"get":{"operationId":"readOrder","responses":{"200":{"content":{"application/json":{"schema":{"properties":{"amount":{"type":"number"}}}}}}}}}}}}`), &imp); err != nil {
		t.Fatal(err)
	}
	const imports = "/crm/services/orders/imports"
	preview := call(200, "POST", imports, imp)
	if !strings.Contains(preview["operations"].([]any)[0].(object)["fields"].([]any)[0].(string), "amount") {
		t.Fatal(preview)
	}
	if strings.Contains(call(200, "GET", "/crm/services", nil)["list"].(string), "readOrder") {
		t.Fatal("preview wrote operation")
	}
	imp["apply"] = true
	call(200, "POST", imports, imp)
	if len(call(200, "POST", imports, imp)["diff"].(object)["unchanged"].([]any)) != 1 {
		t.Fatal("duplicate")
	}
	g := call(201, "POST", "/crm/grants", object{"workspaceId": "demo", "operationId": "readOrder"})
	list := call(200, "GET", "/demo/services", nil)["list"].(string)
	if !strings.Contains(list, "readOrder") || strings.Contains(list, "hidden") {
		t.Fatal(list)
	}
	tr := trigger{"GET", "test.example", "/view/{id}"}
	flow := "/demo/flows/" + call(201, "POST", "/demo/flows", object{"name": "orders", "trigger": tr})["flowId"].(string)
	d := draft{Version: 1, Name: "orders", Trigger: tr, Steps: []step{{ID: "order", Ref: "readOrder"}}, Response: response{200, nil, map[string]string{"value": "$order.amount"}}}
	call(200, "PUT", flow+"/draft", d)
	body := object{"draftVersion": 2}
	body["planHash"] = call(200, "POST", flow+"/validate", body)["planHash"]
	body["expectedActiveRevision"] = nil
	job := call(202, "POST", flow+"/deployments", body)
	if call(202, "DELETE", "/crm/grants/"+g["id"].(string), nil)["status"] != "REVOKING" {
		t.Fatal("revocation")
	}
	call(422, "POST", flow+"/validate", object{"sourceRevision": 1})
	if err = s.runOne(ctx); err != nil {
		t.Fatal(err)
	}
	if call(200, "GET", "/demo/deployments/"+job["deploymentId"].(string), nil)["status"] != "FAILED" {
		t.Fatal("worker")
	}
}
