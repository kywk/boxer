package contracts

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

const sample = `{"planVersion":1,"flowId":"hello","revision":1,"steps":[],"response":{"status":200,"body":{"ok":true}}}`

func TestFixtures(t *testing.T) {
	for name, want := range map[string]error{"valid": nil, "unknown-version": UnsupportedVersion, "tampered": HashMismatch} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile("fixtures/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			p, err := ParsePlugin(data)
			if err != want {
				t.Fatalf("got %v, want %v", err, want)
			}
			if err != nil {
				return
			}
			if err = p.ValidateFixedResponse(); err != nil {
				t.Fatal(err)
			}
			if p.FlowID != "hello" || p.Revision != 1 || p.Response.Status != 200 || string(p.Response.Body) != `{"ok":true}` {
				t.Fatalf("%+v", p)
			}
		})
	}
}

func TestExactHash(t *testing.T) {
	hash := PlanHash(sample)
	if hash != "0358f6cd96e5bb81b91b5e7149102cd951634d119e7db1b8da909264f178bec3" {
		t.Fatal(hash)
	}
	for _, c := range []Config{{sample + "\n", hash}, {sample, strings.ToUpper(hash)}} {
		if _, err := c.Parse(); err != HashMismatch {
			t.Fatal(err)
		}
	}
	spaced := sample + "\n"
	if _, err := (Config{spaced, PlanHash(spaced)}).Parse(); err != nil {
		t.Fatal(err)
	}
}

func TestStrictPlugin(t *testing.T) {
	data, err := json.Marshal(Plugin{PluginName, Config{sample, PlanHash(sample)}})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(string(data), "boxer", "other", 1),
		strings.Replace(string(data), "plan_hash", "Plan_Hash", 1),
		strings.Replace(string(data), `"config":{`, `"config":{"extra":1,`, 1),
		`{"name":"boxer","config":{"plan":{},"plan_hash":"x"}}`,
	} {
		if _, err := ParsePlugin([]byte(bad)); err != InvalidPlugin {
			t.Errorf("got %v", err)
		}
	}
}

func TestStrictPlan(t *testing.T) {
	for _, pair := range [][2]string{
		{`"planVersion":1`, `"planVersion":null`},
		{`"flowId"`, `"FlowId"`}, {`"hello"`, `" "`},
		{`"revision":1`, `"revision":0`},
		{`"steps":[],`, ""}, {`[]`, `null`}, {`[]`, `[{}]`},
		{`200`, `600`}, {`200`, `200.0`}, {`200`, `200,"extra":1`},
		{`,"body":{"ok":true}`, ""},
		{`"ok":true`, `"ok":true,"\u006fk":false`},
		{`"status":200`, `"status":201,"status":200`},
		{"hello", "\xff"},
	} {
		bad := strings.Replace(sample, pair[0], pair[1], 1)
		if _, err := ParsePlan([]byte(bad)); err != InvalidPlan {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if _, err := ParsePlan([]byte(sample + "{}")); err != InvalidPlan {
		t.Fatal(err)
	}
}

func TestCapabilities(t *testing.T) {
	for _, tc := range []struct {
		steps, body string
		want        error
	}{
		{`[{"id":"customer","method":"GET","url":"http://gateway/customers/{id}"}]`, `{}`, UnsupportedCapability},
		{"[]", `"$customer"`, UnsupportedCapability},
		{"[]", `{"nested":["$policies.items"]}`, UnsupportedCapability},
		{"[]", `{"$key":["$100",null,1e400]}`, nil},
	} {
		data := strings.NewReplacer("[]", tc.steps, `{"ok":true}`, tc.body).Replace(sample)
		p, err := ParsePlan([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if got := p.ValidateFixedResponse(); got != tc.want {
			t.Errorf("%s: %v", data, got)
		}
	}
}
