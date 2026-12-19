package composition

import (
	"fmt"
	"slices"
	"testing"
)

func TestValidationOrder(t *testing.T) {
	env, err := Parse[Environment]("environment.yaml", []byte(example(t, "environment")))
	if err != nil {
		t.Fatal(err)
	}
	const source = `apiVersion: boxer/v1
kind: Composition
metadata: {name: order}
spec:
  mode: aggregate
  endpoint: {method: GET, path: /}
  nodes:
    - {id: a, type: set, inputs: {value: b}}
    - {id: b, type: set, inputs: {value: %s}}
    - {id: fetch, type: call, service: %s, method: GET, path: /%s}
    - {id: send, type: response, status: 200, inputs: {body: fetch.body}}
`
	for _, tc := range []struct {
		name, ref, service, extra string
		want                      *Diagnostic
	}{
		{"field before binding and cycle", "a", "missing", ", timeoutMs: 0", &Diagnostic{"flow.yaml", "fetch", "timeoutMs", "invalid timeout", "go", 10, 82}},
		{"binding before cycle", "a", "missing", "", &Diagnostic{"flow.yaml", "fetch", "service", "missing environment binding missing", "go", 10, 40}},
		{"disconnected cycle", "a", "customer-api", "", &Diagnostic{"flow.yaml", "b", "inputs.value", "dependency cycle via a", "go", 9, 42}},
		{"omitted timeout", "request.body", "customer-api", "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flow, err := Parse[Flow]("flow.yaml", []byte(fmt.Sprintf(source, tc.ref, tc.service, tc.extra)))
			if err != nil {
				t.Fatal(err)
			}
			warnings, err := ValidateWithWarnings(flow, env, sandbox)
			if tc.want != nil {
				if got, ok := err.(*Diagnostic); !ok || *got != *tc.want || len(warnings) != 0 {
					t.Fatalf("got %v, warnings %v, want %v without warnings", err, warnings, tc.want)
				}
				return
			}
			want := []Diagnostic{
				{"flow.yaml", "b", "id", "unused node", "go", 9, 12},
				{"flow.yaml", "a", "id", "unused node", "go", 8, 12},
			}
			if err != nil || !slices.Equal(warnings, want) {
				t.Fatalf("got %v, warnings %v, want success with %v", err, warnings, want)
			}
		})
	}
}
