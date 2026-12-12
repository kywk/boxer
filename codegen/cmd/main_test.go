package main

import (
	"bytes"
	"encoding/json"
	"github.com/boxer/codegen/core"
	"github.com/boxer/codegen/ir"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrate(t *testing.T) {
	b, err := os.ReadFile("../testdata/migrate-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "v1.json"), filepath.Join(dir, "draft.json")
	if err := os.WriteFile(in, b, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-input", in, "-host", "api.example.test", "-operation", "lookup=getCustomer", "-operation", "list=getPolicies", "-output"}
	if migrate(append(args, in)) == nil {
		t.Fatal("覆寫原檔")
	}
	if err := migrate(append(args, out)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(in)
	if err != nil || !bytes.Equal(got, b) {
		t.Fatal("原檔變更")
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	var d core.Draft
	if err = json.Unmarshal(data, &d); err != nil || d.Version != 1 || d.Trigger.Path != "/overview/{id}" || len(d.Steps) != 2 || d.Steps[0].Ref != "getCustomer" || d.Steps[1].ID != "policies" || d.Response.Body["items"] != "$policies.items" || bytes.Contains(data, []byte("service")) {
		t.Fatal(string(data), err)
	}
}

func TestPolicies(t *testing.T) {
	b, err := os.ReadFile("../testdata/migrate-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var f ir.GatewayIR
	if err = json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	refs := map[string]string{"lookup": "customer", "list": "policies"}
	run := func(confirm bool) (*core.Draft, error) { return core.Migrate(f, "api.example.test", refs, confirm) }
	c := f.Nodes[2].Config
	c["timeout"] = 900
	c["fallback"] = map[string]any{"strategy": "default-value", "value": []any{}}
	c["retry"] = map[string]any{"maxAttempts": 3, "delay": 50}
	if _, err := run(false); err == nil {
		t.Fatal("未確認選用")
	}
	d, err := run(true)
	if err != nil {
		t.Fatal(err)
	}
	s := d.Steps[1]
	if !s.Optional || string(s.Fallback) != "[]" || s.MaxAttempts != 3 || s.TimeoutMs != 900 || s.DelayMs != 50 {
		t.Fatal(s)
	}
	for _, tc := range []struct {
		field string
		v     any
	}{{"retry", map[string]any{"maxAttempts": 4}}, {"timeout", 3001}, {"method", "POST"}, {"upstream", map[string]any{"name": "api", "provider": "url"}}, {"path", "/other"}} {
		old := c[tc.field]
		c[tc.field] = tc.v
		if _, err := run(true); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Fatal(tc, err)
		}
		c[tc.field] = old
	}
	f.Nodes[0].Config["body"] = "{ 'bad': unknown.id }"
	if _, err := run(true); err == nil {
		t.Fatal("未定義來源")
	}
	delete(refs, "list")
	if _, err := run(true); err == nil || !strings.Contains(err.Error(), "operationRef") {
		t.Fatal(err)
	}
}
