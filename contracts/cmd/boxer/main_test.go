package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const proxyFlow = `apiVersion: boxer/v1
kind: Composition
metadata: {name: update}
spec:
  mode: proxy
  upstream: customer-api
  endpoint: {method: POST, path: /update}
  nodes:
    - {id: before, type: jq, inputs: {data: request.body}, outputMode: single, jq: '.data'}
    - {id: send, type: service_request, inputs: {body: before}}
    - {id: post, type: jq, inputs: {data: service_response.body}, outputMode: single, jq: '.data'}
    - {id: result, type: response, inputs: {body: post}}
`

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestProject(t *testing.T) {
	root := t.TempDir()
	path := func(name string) string { return filepath.Join(root, name) }
	for _, file := range []string{"composition.yaml", "environment.yaml", "tests.yaml"} {
		b, err := os.ReadFile("../../../docs/composition/examples/" + file)
		if err != nil {
			t.Fatal(err)
		}
		put(t, path(file), string(b))
	}
	put(t, path("proxy.yaml"), proxyFlow)
	put(t, path("boxer.yaml"), "module: example.org/multi\nflows: [composition.yaml, proxy.yaml]\nenv: environment.yaml\nsuites: [tests.yaml]\n")
	check := func(want int, args ...string) {
		t.Helper()
		if code, err := run(args); code != want || code == 0 && err != nil {
			t.Fatalf("%v: got %d %v, want %d", args, code, err, want)
		}
	}
	check(0, "validate", root)
	check(0, "test", root)
	check(0, "simulate", root, "--case", "active-only")
	check(0, "generate", "go", root, "--out", path("go"))
	check(2, "generate", "go", root, "--out", path("go"))
	check(0, "generate", "kong", root, "--out", path("kong"))
	b, err := os.ReadFile(path("kong/kong.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"mode: aggregate", "mode: proxy", "upstream: customer-api", "url: https://customer.example.invalid", "~/update$", "type: service_request"} {
		if !strings.Contains(string(b), s) {
			t.Fatal(s)
		}
	}
	put(t, path("proxy.yaml"), strings.Replace(proxyFlow, "  nodes:\n", "  nodes:\n    - {id: ignored, type: static, value: true}\n", 1))
	check(0, "generate", "go", root, "--out", path("static"))
	check(4, "generate", "kong", root, "--out", path("bad"))
	if _, err := os.Stat(path("bad")); !os.IsNotExist(err) {
		t.Fatal("partial Kong output")
	}
	put(t, path("boxer.yaml"), "flows: [../proxy.yaml]\nenv: environment.yaml")
	check(2, "validate", root)
}

func TestGoCapabilities(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "flow.yaml")
	env := "../../../docs/composition/examples/environment.yaml"
	out := filepath.Join(root, "generated")
	const source = `apiVersion: boxer/v1
kind: Composition
metadata: {name: detail}
spec:
  mode: aggregate
  endpoint: {method: GET, path: /detail}
  maxCalls: 2
  nodes:
    - id: detail
      type: call
      service: customer-api
      method: GET
      path: /detail
      headers: {Accept: application/json}
      timeoutMs: 500
      retry: {maxAttempts: 2}
    - {id: result, type: response, status: 200, inputs: {body: detail.body}}
`
	validate := []string{"validate", file, "--env", env}
	generate := []string{"generate", "go", file, "--env", env, "--module", "example.org/detail", "--out", out}
	put(t, file, strings.Replace(source, "Accept:", "X-Unknown:", 1))
	for _, args := range [][]string{validate, generate} {
		if code, err := run(args); code != 4 || err == nil || !strings.Contains(err.Error(), "unsupported header") {
			t.Fatalf("%v: got %d %v", args, code, err)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("partial Go output")
	}
	put(t, file, source)
	for _, args := range [][]string{validate, generate} {
		if code, err := run(args); code != 0 || err != nil {
			t.Fatalf("%v: got %d %v", args, code, err)
		}
	}
}

func TestEditorFiles(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"index.html", "assets/ui.js", "engine/go.js", "engine/go.wasm", "engine/.hidden.js", "engine/secret.yaml", "assets/go.wasm", "private.js"} {
		put(t, filepath.Join(root, name), "<head></head>")
	}
	app, err := editorAssets(root, []byte("</script><script>oops"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/assets/ui.js", "/engine/go.js", "/engine/go.wasm", "/engine/secret.yaml", "/engine/.hidden.js", "/assets/go.wasm", "/private.js", "/engine/../index.html", "/engine/"} {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		switch path {
		case "/", "/assets/ui.js", "/engine/go.js", "/engine/go.wasm":
			if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Security-Policy"), "'wasm-unsafe-eval'") || strings.Contains(w.Body.String(), "<script>oops") {
				t.Fatal(path, w)
			}
			if path == "/engine/go.wasm" && w.Header().Get("Content-Type") != "application/wasm" {
				t.Fatal(w)
			}
		default:
			if w.Code != 404 {
				t.Fatal(path, w.Code)
			}
		}
	}
	if err := os.Symlink(filepath.Join(root, "private.js"), filepath.Join(root, "engine/link.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := editorAssets(root, nil); err == nil {
		t.Fatal("followed symlink")
	}
}

func TestKongProjectRejection(t *testing.T) {
	const examples = "../../../docs/composition/examples/"
	base, err := os.ReadFile(examples + "composition.yaml")
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(examples + "environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, anchor, extra, location, field, reason string }{
		{"recovery", "mode: aggregate", "\n  onError: {jq: '{status: 502, body: .error.node}'}", "10:17", "spec.onError.jq", "unsupported flow error handler"},
		{"body", "id: request.path.id", "\n        body: request.body", "18:15", "customer inputs.body", "full path parameter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			put(t, filepath.Join(root, "boxer.yaml"), "flows: [proxy.yaml, last.yaml]\nenv: environment.yaml\n")
			put(t, filepath.Join(root, "environment.yaml"), string(env))
			put(t, filepath.Join(root, "proxy.yaml"), proxyFlow)
			put(t, filepath.Join(root, "last.yaml"), strings.Replace(string(base), tc.anchor, tc.anchor+tc.extra, 1))
			if code, err := run([]string{"validate", root, "--target", "go"}); code != 0 || err != nil {
				t.Fatal(code, err)
			}
			out := filepath.Join(root, "out")
			for _, args := range [][]string{{"validate", root, "--target", "kong"}, {"generate", "kong", root, "--out", out}} {
				code, err := run(args)
				if code != 4 || err == nil {
					t.Fatalf("%v: %d %v", args, code, err)
				}
				for _, part := range []string{"[kong]", "last.yaml:" + tc.location, tc.field, tc.reason} {
					if !strings.Contains(err.Error(), part) {
						t.Fatalf("missing %q: %v", part, err)
					}
				}
				if strings.Contains(err.Error(), ".error.node") || strings.Contains(err.Error(), ".example.invalid") {
					t.Fatal("diagnostic leaks input")
				}
				if _, err := os.Stat(out); !os.IsNotExist(err) {
					t.Fatal("partial Kong output")
				}
			}
		})
	}
}
