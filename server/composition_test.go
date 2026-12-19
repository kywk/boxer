package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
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

type graphStub struct {
	drift, unhealthy atomic.Bool
	mu               sync.Mutex
	calls            []string
	failAt           int
}

func (g *graphStub) failOnCall(n int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failAt = n
}

func (g *graphStub) record(call string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, call)
	return len(g.calls) == g.failAt
}

func (g *graphStub) expect(t *testing.T, want ...string) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	if !slices.Equal(g.calls, want) {
		t.Fatalf("control plane writes and probes = %v, want %v", g.calls, want)
	}
	g.calls = nil
	g.failAt = 0
}

// Simulate isolated Admin and proxy endpoints. The proxy intentionally has
// no legacy hash header, even on a successful request.
func syntheticGraph(t *testing.T, beforeWrite func()) *graphStub {
	t.Helper()
	g := new(graphStub)
	routes, plugins := []object{}, []object{}
	var mu sync.Mutex
	admin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var v object
		if r.Method != "GET" {
			if beforeWrite != nil {
				beforeWrite()
			}
			if g.record(r.Method + " " + r.URL.Path) {
				w.WriteHeader(503)
				return
			}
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
			if g.drift.Load() {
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
		g.record("probe")
		if g.unhealthy.Load() {
			w.WriteHeader(502)
		}
	}))
	t.Cleanup(proxy.Close)
	t.Setenv("BOXER_KONG_ADMIN", admin.URL)
	t.Setenv("BOXER_KONG_PROBES", proxy.URL)
	t.Setenv("BOXER_KONG_TOKEN", "synthetic")
	t.Setenv("BOXER_COMPOSITION_KONG_HOST", "graph.example.test")
	return g
}

func TestKongPreview(t *testing.T) {
	g := syntheticGraph(t, nil)
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const examples = "../docs/composition/examples/"
	const proxy = "../lab/b3/gateway/project/"
	base := read(examples + "composition.yaml")
	for _, tc := range []struct{ name, source, dir, mode string }{
		{"C001", base, examples, "aggregate"},
		{"proxy", read(proxy + "flow.yaml"), proxy, "proxy"},
		{"recovery", strings.Replace(base, "mode: aggregate", "mode: aggregate\n  onError: {jq: '{status: 502, body: .error.node}'}", 1), examples, ""},
		{"body", strings.Replace(base, "id: request.path.id", "id: request.path.id\n        body: request.body", 1), examples, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := composition.Parse[composition.Flow](tc.name, []byte(tc.source))
			if err != nil {
				t.Fatal(err)
			}
			env, err := composition.Parse[composition.Environment]("environment", []byte(read(tc.dir+"environment.yaml")))
			if err != nil {
				t.Fatal(err)
			}
			if err := composition.Validate(f, env, func(string, string) bool { return true }); err != nil {
				t.Fatal(err)
			}
			raw, err := renderExport(f, env)
			g.expect(t)
			if tc.mode == "" {
				if err != invalid("target") || raw != nil {
					t.Fatalf("expected target error without preview, got %v (%d bytes)", err, len(raw))
				}
				return
			}
			var files exportFiles
			if err != nil || json.Unmarshal(raw, &files) != nil || !strings.Contains(files.Kong, "mode: "+tc.mode) || files.Dependencies == "" {
				t.Fatalf("missing %s preview: %v", tc.mode, err)
			}
		})
	}
}
