package konggen

import (
	"os"
	"path/filepath"
	"reflect"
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
