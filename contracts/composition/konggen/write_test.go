package konggen

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boxer/contracts/composition"
	"gopkg.in/yaml.v3"
)

func TestWrite(t *testing.T) {
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	const examples = "../../../docs/composition/examples/"
	data := read(examples + "composition.yaml")
	f, err := composition.Parse[composition.Flow]("flow", data)
	if err != nil {
		t.Fatal(err)
	}
	e, err := composition.Parse[composition.Environment]("env", read(examples+"environment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	checkLast := func(t *testing.T, last *flow, want string) {
		t.Helper()
		dir := t.TempDir()
		err := WriteProject(dir, []*flow{f, last}, e)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %q, got %v", want, err)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal(files, err)
		}
	}
	// Keep the last flow distinct so name and route checks cannot mask its error.
	variant := strings.NewReplacer("customer-overview", "second", "/overview", "/second").Replace(string(data))
	t.Run("flow recovery", func(t *testing.T) {
		for _, jq := range []string{"{status: 502, body: .error.node}", "["} {
			src := strings.Replace(variant, "  mode: aggregate", "  mode: aggregate\n  onError: {jq: \""+jq+"\"}", 1)
			doc, err := composition.Parse[composition.Flow]("recovery.yaml", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			err = Write(dir, doc, e)
			want := "recovery.yaml:10:17 [kong]  spec.onError.jq"
			if jq == "[" {
				want = "recovery.yaml:10:12 [go]  onError.jq"
			}
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), ".error.node") {
				t.Fatalf("want %q, got %v", want, err)
			}
			if jq != "[" {
				checkLast(t, doc, want)
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		}
	})
	t.Run("call inputs", func(t *testing.T) {
		for _, path := range []string{"{id}", "prefix{body}", "{body}"} {
			src := strings.Replace(variant, "/customers/{id}\n", "/customers/"+path+"\n", 1)
			input := "body: request.path.id"
			if path == "{id}" {
				input = "id: request.path.id\n        body: request.body"
			}
			src = strings.Replace(src, "id: request.path.id", input, 1)
			doc, err := composition.Parse[composition.Flow]("body.yaml", []byte(src))
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			err = Write(dir, doc, e)
			if path == "{body}" {
				if err != nil {
					t.Fatal(err)
				}
				continue
			}
			if err == nil || !strings.Contains(err.Error(), "[kong] customer inputs.body") {
				t.Fatalf("%s: %v", path, err)
			}
			if path == "{id}" {
				checkLast(t, doc, "[kong] customer inputs.body")
			}
			if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
				t.Fatal(files, err)
			}
		}
	})
	dir := t.TempDir()
	if err := Write(dir, f, e); err != nil {
		t.Fatal(err)
	}
	var src struct{ Spec struct{ Nodes any } }
	var out struct {
		Routes []struct {
			Methods, Paths []string
			Plugins        []struct {
				Name   string
				Config map[string]any
			}
		}
	}
	if err := yaml.Unmarshal(data, &src); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(read(filepath.Join(dir, "kong.yaml")), &out); err != nil {
		t.Fatal(err)
	}
	r := out.Routes[0]
	p := r.Plugins[0]
	want := map[string]any{"mode": "aggregate", "path": f.Spec.Endpoint.Path, "nodes": src.Spec.Nodes, "services": map[string]any{"customer-api": "https://customer.example.invalid", "policy-api": "https://policy.example.invalid"}}
	if r.Methods[0] != "GET" || r.Paths[0] != "~/customers/[^/]+/overview$" || p.Name != "boxer" || !reflect.DeepEqual(p.Config, want) {
		t.Fatalf("%+v", r)
	}
	if got := routePath("/v1.0/{a}/{b}+"); got != `~/v1\.0/[^/]+/[^/]+\+$` {
		t.Fatal(got)
	}
}

func TestWriteGatewayRetry(t *testing.T) {
	const lab = "../../../lab/b3/gateway/"
	read := func(path string) []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	f, err := composition.Parse[composition.Flow]("flow", read(lab+"project/flow.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := composition.Parse[composition.Environment]("env", read(lab+"project/environment.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := Write(dir, f, e); err != nil {
		t.Fatal(err)
	}
	got := read(filepath.Join(dir, "kong.yaml"))
	if string(got) != string(read(lab+"kong.yaml")) {
		t.Fatalf("gateway fixture differs from generated configuration:\n%s", got)
	}
}
