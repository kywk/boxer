package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	const input = `environment:
  target: boxer-jq
  installed: {boxer-jq: 0.1.0}
  version: 0.1.0
  existing: []
  capabilities:
    boxer-jq: {version: 0.1.0, verified_bodies: [request], fields: [request_jq_program]}
config: {request_jq_program: .}
`
	var out bytes.Buffer
	for _, extra := range []string{"workflow: {}", "---\n{}", "config: {}"} {
		if err := run([]string{"export"}, strings.NewReader(input+extra), &out); err == nil || out.Len() != 0 {
			t.Fatal("expected rejection without output")
		}
	}
	if err := run([]string{"validate"}, strings.NewReader(input), &out); err != nil || out.Len() != 0 {
		t.Fatal(err)
	}
	if err := run([]string{"export"}, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "name: boxer-jq\nconfig:\n    request_jq_program: .\n" {
		t.Fatal(out.String())
	}
}
