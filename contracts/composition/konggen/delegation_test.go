package konggen

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const fixture = `
environment:
  target: boxer-jq
  version: 0.1.0
  installed: {boxer-jq: 0.1.0}
  existing: []
  capabilities:
    boxer-jq:
      version: 0.1.0
      verified_bodies: [request, response]
      fields: [request_jq_program, response_jq_program, request_if_media_type,
               response_if_media_type, response_if_status_code,
               request_jq_program_options, response_jq_program_options]
config:
  request_jq_program: ' .trace += ["req"] '
  response_jq_program: '.trace += ["res"]'
  request_if_media_type: [application/json]
  response_if_media_type: [application/json, text/json]
  response_if_status_code: [201, 200]
  request_jq_program_options: {compact_output: false, ascii_output: true}
  response_jq_program_options: {join_output: false, raw_output: true, sort_keys: true}
`

func delegation(t *testing.T) HTTPDelegation {
	t.Helper()
	var d HTTPDelegation
	if err := yaml.Unmarshal([]byte(fixture), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHTTPSelection(t *testing.T) {
	d := delegation(t)
	e := &d.Environment
	c := e.Capabilities["boxer-jq"]
	c.Version = "synthetic"
	e.Capabilities["jq"] = c
	e.Installed["jq"] = c.Version
	for _, target := range []string{"jq", "boxer-jq"} {
		e.Target = target
		e.Version = e.Installed[target]
		p, err := CompileHTTPDelegation(d)
		if err != nil {
			t.Fatal(err)
		}
		b, err := yaml.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := yaml.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, map[string]any{"name": target, "config": delegation(t).Config}) {
			t.Fatalf("unexpected output %s", b)
		}
	}
}

func TestHTTPRejection(t *testing.T) {
	for _, tc := range [][2]string{
		{"target: boxer-jq", "target: auto"},
		{"installed: {boxer-jq: 0.1.0}", "installed: {jq: synthetic}"},
		{"installed: {boxer-jq: 0.1.0}", "installed: {boxer-jq: old}"},
		{"      version: 0.1.0", "      version: old"},
		{"[request, response]", "[request]"},
		{"fields: [request_jq_program,", "fields: ["},
		{"existing: []", "existing: [response]"},
		{"existing: []", "existing: [request]"},
		{"existing: []", ""},
		{"existing: []", "existing: [workflow]"},
		{"[201, 200]", "['200']"},
		{"[201, 200]", "[600]"},
		{"[application/json]", "[1]"},
		{"compact_output: false", "compact_output: 'false'"},
		{"ascii_output", "other"},
		{"config:", "config:\n  target: jq"},
		{`.trace += ["req"]`, "env"},
		{`.trace += ["req"]`, ".["},
	} {
		t.Run(tc[1], func(t *testing.T) {
			var d HTTPDelegation
			if err := yaml.Unmarshal([]byte(strings.Replace(fixture, tc[0], tc[1], 1)), &d); err != nil {
				t.Fatal(err)
			}
			if p, err := CompileHTTPDelegation(d); err == nil || p.Name != "" {
				t.Fatal("accepted invalid delegation")
			}
		})
	}
	d := delegation(t)
	d.Config = map[string]any{}
	if _, err := CompileHTTPDelegation(d); err == nil {
		t.Fatal("missing program")
	}
	d.Config["request_jq_program"] = "."
	d.Environment.Existing = []string{"response"}
	if _, err := CompileHTTPDelegation(d); err != nil {
		t.Fatal(err)
	}
}
