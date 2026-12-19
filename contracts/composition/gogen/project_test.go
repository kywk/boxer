package gogen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boxer/contracts/composition"
)

func proxyFlow() *composition.Document[composition.Flow] {
	f := &composition.Document[composition.Flow]{File: "update.yaml"}
	f.Metadata.Name = "update-customer"
	f.Spec = composition.Flow{
		Mode: "proxy", Upstream: "original",
		Endpoint: composition.Endpoint{Method: "POST", Path: "/customers/{id}/overview"},
		Nodes: []composition.Node{
			{ID: "clean", Type: "jq", Inputs: map[string]string{"payload": "request.body"}, OutputMode: "single", JQ: ".payload | del(.private)"},
			{ID: "send", Type: "service_request", Inputs: map[string]string{"body": "clean"}},
			{ID: "format", Type: "jq", Inputs: map[string]string{"reply": "service_response.body"}, OutputMode: "single", JQ: "{customer:.reply.id}"},
			{ID: "result", Type: "response", Inputs: map[string]string{"body": "format"}},
		},
	}
	return f
}

func TestProject(t *testing.T) {
	e := example[composition.Environment](t, "environment")
	e.Spec.Services["original"] = composition.Service{Provider: "url", URL: "https://example.invalid"}
	update := proxyFlow()
	raw := proxyFlow()
	raw.Metadata.Name = "raw"
	raw.Spec.Endpoint.Method = "PUT"
	raw.Spec.Nodes = raw.Spec.Nodes[2:]
	raw.Spec.Nodes[1].Status = 201
	aggregate := example[composition.Flow](t, "composition")
	dir := t.TempDir()
	if err := WriteProject(dir, "example.org/api", []*composition.Document[composition.Flow]{aggregate, update, raw}, e); err != nil {
		t.Fatal(err)
	}
	// Compile an independent consumer with the generated dependency pins.
	client := t.TempDir()
	for _, name := range []string{"go.mod", "go.sum", "consumer_test.go"} {
		src := filepath.Join(dir, name)
		if name == "consumer_test.go" {
			src = filepath.Join("testdata", name)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			t.Fatal(err)
		}
		if name == "go.mod" {
			data = []byte(strings.Replace(string(data), "module example.org/api", "module example.org/consumer", 1) + "\nrequire example.org/api v0.0.0\nreplace example.org/api => " + dir + "\n")
		}
		if err := os.WriteFile(filepath.Join(client, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "test", "-v", "./...")
	cmd.Dir = client
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	t.Logf("%s", out)
}

func TestProjectRejects(t *testing.T) {
	e := example[composition.Environment](t, "environment")
	e.Spec.Services["original"] = composition.Service{Provider: "url", URL: "https://example.invalid"}
	for name, change := range map[string]func(*composition.Flow){
		"route":    func(f *composition.Flow) { f.Endpoint.Path = "/customers/{other}/overview" },
		"overlap":  func(f *composition.Flow) { f.Endpoint.Path = "/customers/1/{action}" },
		"name":     func(f *composition.Flow) { f.Endpoint.Method = "PATCH" },
		"binding":  func(f *composition.Flow) { f.Upstream = "unknown" },
		"request":  func(f *composition.Flow) { f.Nodes[1].Inputs["body"] = "format" },
		"response": func(f *composition.Flow) { f.Nodes[3].Inputs["body"] = "missing" },
	} {
		t.Run(name, func(t *testing.T) {
			a, b := proxyFlow(), proxyFlow()
			b.File = "other.yaml"
			b.Metadata.Name = "other"
			if name == "name" {
				b.Metadata.Name = "update_customer"
			}
			if name != "route" && name != "overlap" {
				b.Spec.Endpoint.Path = "/other"
			}
			change(&b.Spec)
			dir := t.TempDir()
			err := WriteProject(dir, "example.org/api", []*composition.Document[composition.Flow]{a, b}, e)
			if err == nil || !strings.Contains(err.Error(), b.File) {
				t.Fatalf("expected source diagnostic, got %v", err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
				t.Fatalf("partial output %v %v", entries, err)
			}
		})
	}
}

func TestProjectErrorOrderPreservesOutput(t *testing.T) {
	e := example[composition.Environment](t, "environment")
	e.Spec.Services["original"] = composition.Service{Provider: "url", URL: "https://example.invalid"}
	dir := t.TempDir()
	path := filepath.Join(dir, "handler.go")
	if err := os.WriteFile(path, []byte("existing"), 0644); err != nil {
		t.Fatal(err)
	}
	a, b := proxyFlow(), proxyFlow()
	b.File = "other.yaml"
	check := func(want string, flows ...*composition.Document[composition.Flow]) {
		t.Helper()
		err := WriteProject(dir, "example.org/api", flows, e)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %q, got %v", want, err)
		}
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
			t.Fatalf("unexpected output %v %v", entries, err)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != "existing" {
			t.Fatalf("changed output %q %v", data, err)
		}
	}
	check("other.yaml (update-customer, flow 1): route conflict", a, b, nil)
	b.Spec.Endpoint.Method = "PATCH"
	check("handler name conflict with update.yaml (update-customer, flow 0)", a, b, nil)
	check("output directory must be empty", a)
}
