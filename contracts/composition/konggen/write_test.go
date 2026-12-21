package konggen

import (
	"fmt"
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
	// Single-flow decisions live in TestTargetCases. Keep source diagnostics
	// and the distinct last flow here to exercise project atomicity.
	for _, tc := range []struct{ variant, file, want string }{
		{"handler", "recovery.yaml", "recovery.yaml:10:17 [kong]  spec.onError.jq"},
		{"syntax", "recovery.yaml", "recovery.yaml:10:12 [go]  onError.jq"},
		{"extra", "body.yaml", "[kong] customer inputs.body"},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			doc, err := composition.Parse[composition.Flow](tc.file, read("../testdata/targets/"+tc.variant+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.variant == "extra" || tc.variant == "handler" {
				checkLast(t, doc, tc.want)
			}
			if tc.file == "recovery.yaml" {
				dir := t.TempDir()
				err = Write(dir, doc, e)
				if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), ".error.node") {
					t.Fatalf("want %q, got %v", tc.want, err)
				}
				if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
					t.Fatal(files, err)
				}
			}
		})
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

func TestRepeatedParameterBoundaries(t *testing.T) {
	if repeatedParameter(strings.Split("/x/x/{id}/{ID}/prefix{id}/{id}suffix", "/")) {
		t.Fatal("only identical whole parameter segments should count as duplicates")
	}
}

func TestFlowControlExport(t *testing.T) {
	src, err := os.ReadFile("../testdata/targets/flow-control.yaml")
	if err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile("../../../docs/composition/examples/environment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	e, err := composition.Parse[composition.Environment]("env", env)
	if err != nil {
		t.Fatal(err)
	}
	parse := func(s string) *flow {
		t.Helper()
		f, err := composition.Parse[composition.Flow]("flow.yaml", []byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := parse(string(src))
	dir := t.TempDir()
	if err := Write(dir, f, e); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "kong.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Routes []struct {
			Plugins []struct {
				Config struct {
					Nodes    []composition.Node
					Services map[string]string
				}
			}
		}
	}
	if err := yaml.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	got := out.Routes[0].Plugins[0].Config
	if !reflect.DeepEqual(got.Nodes, f.Spec.Nodes) || len(got.Services) != 2 {
		t.Fatalf("lost branch references, order or dependencies: %+v", got)
	}
	var cases []string
	for i := 0; i < 51; i++ {
		cases = append(cases, fmt.Sprintf("case%d: policies.body", i))
	}
	const original = `"1": policies.body, "true": policies.body`
	full := strings.Replace(string(src), original, strings.Join(cases[:50], ", "), 1)
	if err := Write(t.TempDir(), parse(full), e); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ from, to, field string }{
		{".code == 200", ".code as $c | $c == 200", "jq"},
		{original, strings.Join(cases, ", "), "cases"},
		{"items: indexed", "line-items: indexed", "inputs"},
		{"then: selectPolicy", "then: customer.headers", "then"},
		{"[combined, empty]", "[" + strings.Repeat("empty, ", 50) + "empty]", "branches"},
	} {
		bad := parse(strings.Replace(string(src), tc.from, tc.to, 1))
		if err := Write(t.TempDir(), bad, e); err == nil || !strings.Contains(err.Error(), "[kong]") || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("expected Kong rejection of %s, got %v", tc.field, err)
		}
	}
}
