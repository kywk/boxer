package core_test

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/boxer/codegen/ir"
	"github.com/boxer/codegen/targets/golang"
	"github.com/boxer/codegen/targets/kong"
)

func fixture(t *testing.T, name string) *ir.GatewayIR {
	t.Helper()
	b, err := os.ReadFile("../testdata/flow-" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	var f ir.GatewayIR
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return &f
}

func TestTemplates(t *testing.T) {
	for _, name := range []string{"user-profile", "order-switch", "dashboard"} {
		f := fixture(t, name)
		g, err := golang.Generate(f)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err := parser.ParseFile(token.NewFileSet(), g.Filename, g.Code, parser.AllErrors); err != nil {
			t.Fatal(err)
		}
		if l, err := kong.Generate(f); err != nil || l.Code == "" {
			t.Fatal(name, err)
		}
	}
}

func TestBlockExport(t *testing.T) {
	for field, change := range map[string]func(*ir.GatewayIR){
		"version":      func(f *ir.GatewayIR) { f.Version = "2.0" },
		"strategy":     func(f *ir.GatewayIR) { f.Nodes[0].Config["strategy"] = "race" },
		"timeout":      func(f *ir.GatewayIR) { f.Nodes[0].Config["timeout"] = 500 },
		"retry":        func(f *ir.GatewayIR) { f.Nodes[1].Config["retry"] = map[string]any{"maxAttempts": 2} },
		"fallback":     func(f *ir.GatewayIR) { f.Nodes[1].Config["fallback"] = map[string]any{"strategy": "skip"} },
		"headers":      func(f *ir.GatewayIR) { f.Nodes[5].Config["headers"] = map[string]any{"X-Test": "ok"} },
		"branches":     func(f *ir.GatewayIR) { f.Nodes[1].Type = "transform" },
		"body":         func(f *ir.GatewayIR) { f.Nodes[5].Config["body"] = "$eval(dashboard)" },
		"sourceHandle": func(f *ir.GatewayIR) { f.Edges[3].SourceHandle = "error" },
	} {
		f := fixture(t, "dashboard")
		change(f)
		_, g := golang.Generate(f)
		_, l := kong.Generate(f)
		_, deck := kong.DeckConfig(f, "example.lua")
		for _, err := range []error{g, l, deck} {
			if err == nil || !strings.Contains(err.Error(), field) {
				t.Fatal(field, err)
			}
		}
	}
	for _, raw := range []string{`{"program":[]}`, `{"onError":[]}`, `{"version":"2","version":"1.0"}`, `{"nodes":[{"optional":true}]}`} {
		if json.Unmarshal([]byte(raw), new(ir.GatewayIR)) == nil {
			t.Fatal(raw)
		}
	}
}
