package gogen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boxer/contracts/composition"
)

func TestGeneratedProxyFollowup(t *testing.T) {
	f, err := composition.Parse[composition.Flow]("follow.yaml", []byte(`apiVersion: boxer/v1
kind: Composition
metadata: {name: follow}
editor: {note: never-ship}
spec:
  endpoint: {method: POST, path: /items}
  mode: proxy
  upstream: original
  maxCalls: 3
  nodes:
    - {id: key, type: jq, inputs: {v: service_response.body}, jq: '.v.id', outputMode: single}
    - id: detail
      type: call
      service: original
      method: GET
      path: /details/{id}
      inputs: {id: key}
      headers: {Accept: application/json}
      retry: {maxAttempts: 2}
      timeoutMs: 500
    - {id: other, type: static, value: {items: [1, null]}}
    - {id: pick, type: branch, inputs: {id: key}, jq: '.id == "A"', then: detail.body, else: other}
    - {id: result, type: response, inputs: {body: pick}}
`))
	if err != nil {
		t.Fatal(err)
	}
	e := example[composition.Environment](t, "environment")
	e.Spec.Services["original"] = composition.Service{Provider: "url", URL: "https://example.invalid/base"}
	dir := t.TempDir()
	budget, err := composition.Parse[composition.Flow]("budget.yaml", []byte(`apiVersion: boxer/v1
kind: Composition
metadata: {name: budget}
spec:
  endpoint: {method: GET, path: /budget}
  mode: aggregate
  maxCalls: 1
  nodes:
    - {id: probe, type: call, service: original, method: GET, path: /budget, retry: {maxAttempts: 2, safe: true}}
    - {id: result, type: response, status: 200, inputs: {body: probe.body}}
`))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteProject(dir, "example.org/api", []*composition.Document[composition.Flow]{f, budget}, e); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "flow_follow_handler.go"))
	if err != nil || strings.Contains(string(data), "never-ship") || !strings.Contains(string(data), "composition.Retry{") {
		t.Fatalf("%v %s", err, data)
	}
	runGenerated(t, dir, "follow_test.go")
}

func runGenerated(t *testing.T, dir, name string) {
	t.Helper()
	test, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, name), test, 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

func TestGeneratedCacheLogRecovery(t *testing.T) {
	f, err := composition.Parse[composition.Flow]("cache.yaml", []byte(`apiVersion: boxer/v1
kind: Composition
metadata: {name: remember}
spec:
  endpoint: {method: GET, path: /remember}
  mode: aggregate
  onError: {jq: '{status: 403, headers: {"X-Code": .error.code}, body: .error.node}'}
  nodes:
    - {id: audit, type: log, requiredEffect: true, inputs: {payload: request.body}}
    - {id: key, type: static, value: item}
    - {id: read, type: cache, operation: get, inputs: {key: key}, onError: fail}
    - {id: save, type: cache, operation: set, after: [read], inputs: {key: key, value: request.body}, ttlMs: 60000, onError: fail}
    - {id: result, type: response, after: [save], status: 200, inputs: {body: read.value}}
`))
	if err != nil {
		t.Fatal(err)
	}
	e := example[composition.Environment](t, "environment")
	dir := t.TempDir()
	e.Spec.Cache = composition.CacheConfig{Backend: "redis", Address: "private.invalid:6379"}
	if err := Write(dir, "example.org/api", f, e); err == nil || !strings.Contains(err.Error(), "unsupported cache") || strings.Contains(err.Error(), "private.invalid") {
		t.Fatalf("expected explicit safe rejection, got %v", err)
	}
	e.Spec.Cache = composition.CacheConfig{Backend: "local", MaxEntries: 8}
	unsafe := *f
	unsafe.Metadata.Name = "unsafe"
	unsafe.Spec.Endpoint.Path = "/unsafe"
	unsafe.Spec.OnError.JQ = `{status: 401, headers: {"Set-Cookie": "secret"}, body: "secret"}`
	if err := WriteProject(dir, "example.org/api", []*composition.Document[composition.Flow]{f, &unsafe}, e); err != nil {
		t.Fatal(err)
	}
	runGenerated(t, dir, "cache_test.go")
}
