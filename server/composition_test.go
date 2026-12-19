package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/boxer/contracts/composition"
)

const sampleComposition = `apiVersion: boxer/v1
kind: Composition
metadata: {name: demo-flow}
spec:
  mode: aggregate
  endpoint: {method: GET, path: "/overview/{id}"}
  nodes:
    - id: customer
      type: call
      service: customers
      method: GET
      path: /customers/{id}
      inputs: {id: request.path.id}
    - id: result
      type: response
      status: 200
      inputs: {body: customer.body}
`

func TestCompositionExport(t *testing.T) {
	for _, raw := range []string{"# Bearer example", "# opaque-session", `"Authoriz\u0061tion": value`, "editor: {access_token: value}", "url: https://user:pass@example.invalid"} {
		if !unsafeYAML(raw, "opaque-session") {
			t.Fatal("credential accepted")
		}
	}
	const local = `apiVersion: boxer/v1
kind: Composition
metadata: {name: echo}
spec:
  mode: aggregate
  endpoint:
    method: GET
    path: /echo/{id}
  nodes:
    - {id: result, type: response, status: 200, inputs: {body: request.path.id}}
`
	if unsafeYAML(local, "") {
		t.Fatal("safe draft rejected")
	}
	f, err := composition.Parse[composition.Flow]("flow", []byte(local))
	if err != nil {
		t.Fatal(err)
	}
	env, _, err := new(server).compositionEnvironment(nil, "demo", f)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := renderExport(f, env)
	if err != nil {
		t.Fatal(err)
	}
	var files exportFiles
	if json.Unmarshal(raw, &files) != nil || !strings.Contains(files.Kong, "mode: aggregate") || !strings.Contains(files.Dependencies, "boxer") || strings.Contains(files.Kong, "plan:") {
		t.Fatal("unexpected Kong export")
	}
}
