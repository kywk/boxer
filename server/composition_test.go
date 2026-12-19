package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/boxer/contracts/composition"
)

const sampleComposition = `apiVersion: boxer/v1
kind: Composition
metadata: {name: demo-flow}
spec:
  mode: aggregate
  endpoint: {method: GET, path: "/overview/{id}"}
  nodes:
    - id: customer
      type: call
      service: customers
      method: GET
      path: /customers/{id}
      inputs: {id: request.path.id}
    - id: result
      type: response
      status: 200
      inputs: {body: customer.body}
`

func TestCompositionExport(t *testing.T) {
	for _, raw := range []string{"# Bearer example", "# opaque-session", `"Authoriz\u0061tion": value`, "editor: {access_token: value}", "url: https://user:pass@example.invalid"} {
		if !unsafeYAML(raw, "opaque-session") {
			t.Fatal("credential accepted")
		}
	}
	const local = `apiVersion: boxer/v1
kind: Composition
metadata: {name: echo}
spec:
  mode: aggregate
  endpoint:
    method: GET
    path: /echo/{id}
  nodes:
    - {id: result, type: response, status: 200, inputs: {body: request.path.id}}
`
	if unsafeYAML(local, "") {
		t.Fatal("safe draft rejected")
	}
	f, err := composition.Parse[composition.Flow]("flow", []byte(local))
	if err != nil {
		t.Fatal(err)
	}
	env, _, err := new(server).compositionEnvironment(nil, "demo", f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := renderExport(f, env)
	if err != nil {
		t.Fatal(err)
	}
	var files exportFiles
	if json.Unmarshal(raw, &files) != nil || !strings.Contains(files.Kong, "mode: aggregate") || !strings.Contains(files.Dependencies, "boxer") || strings.Contains(files.Kong, "plan:") {
		t.Fatal("unexpected Kong export")
	}
}

// Simulate isolated Admin and proxy endpoints. The proxy intentionally has
// no legacy hash header, even on a successful request.
func syntheticGraph(t *testing.T) (*atomic.Int32, *atomic.Bool, *atomic.Bool) {
	t.Helper()
	var writes atomic.Int32
	var drift, unhealthy atomic.Bool
	routes, plugins := []object{}, []object{}
	var mu sync.Mutex
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var v object
		if r.Method != "GET" {
			writes.Add(1)
			if json.NewDecoder(r.Body).Decode(&v) != nil {
				w.WriteHeader(400)
				return
			}
		}
		enc := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
		case "GET /routes":
			enc.Encode(object{"data": routes})
		case "POST /routes":
			v["id"] = "rid"
			routes = append(routes, v)
			enc.Encode(v)
		case "PATCH /routes/rid":
			routes[0]["paths"] = v["paths"]
			enc.Encode(routes[0])
		case "GET /routes/rid/plugins":
			if drift.Load() {
				enc.Encode(object{"data": []object{}})
				return
			}
			enc.Encode(object{"data": plugins})
		case "POST /routes/rid/plugins", "PUT /plugins/pid":
			v["id"] = "pid"
			v["route"] = object{"id": "rid"}
			plugins = []object{v}
			enc.Encode(v)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(admin.Close)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "graph.example.test" || r.URL.Path != "/overview/C001" || r.Header.Get("Kong-Admin-Token") != "" {
			t.Error("incorrect probe")
		}
		if unhealthy.Load() {
			w.WriteHeader(502)
		}
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("BOXER_KONG_ADMIN", admin.URL)
	t.Setenv("BOXER_KONG_PROBES", proxy.URL)
	t.Setenv("BOXER_KONG_TOKEN", "synthetic")
	t.Setenv("BOXER_COMPOSITION_KONG_HOST", "graph.example.test")
	return &writes, &drift, &unhealthy
}
