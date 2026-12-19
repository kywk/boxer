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
	if err := Write(dir, "example.org/api", f, e); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "flow_follow_handler.go"))
	if err != nil || strings.Contains(string(data), "never-ship") || !strings.Contains(string(data), "composition.Retry{") {
		t.Fatalf("%v %s", err, data)
	}
	test, err := os.ReadFile("testdata/follow_test.go")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "follow_test.go"), test, 0644); err != nil {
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
