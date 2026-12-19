package composition

import (
	"context"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func example(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../docs/composition/examples/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func sandbox(service, destination string) bool {
	return destination == "https://"+strings.TrimSuffix(service, "-api")+".example.invalid"
}
func TestExamples(t *testing.T) {
	data := example(t, "composition")
	f, err := Parse[Flow]("composition.yaml", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	e, err := Parse[Environment]("environment.yaml", []byte(example(t, "environment")))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Parse[Suite]("tests.yaml", []byte(example(t, "tests")))
	if err != nil {
		t.Fatal(err)
	}
	if err = Validate(f, e, sandbox); err != nil {
		t.Fatal(err)
	}
	if err = Test(f, e, s); err != nil {
		t.Fatal(err)
	}
	moved, err := Parse[Flow]("moved", []byte(strings.Replace(data, "240", "320", 1)))
	if err != nil || !reflect.DeepEqual(moved.Spec, f.Spec) || reflect.DeepEqual(moved.Editor, f.Editor) {
		t.Fatal("editor isolation", err)
	}
	c := s.Spec.Cases[0]
	want := c.Expect.Calls["customer"]
	want.Count++
	c.Expect.Calls["customer"] = want
	if err := Test(f, e, s); err == nil || !strings.Contains(err.Error(), "expect.calls.customer") {
		t.Fatal(err)
	}
}

func TestReject(t *testing.T) {
	flow, env := example(t, "composition"), example(t, "environment")
	for _, tc := range []struct {
		name, from, to, reason string
		environment            bool
	}{
		{"method", "method: GET", "method: POST", "only GET", false},
		{"reference", "customer.body", "unknown.body", "unknown reference", false},
		{"field", "customer.body", "customer.typo", "invalid reference", false},
		{"cycle", "request.path.id", "compose", "dependency cycle", false},
		{"after", "type: call", "type: call\n      after: [compose]", "dependency cycle", false},
		{"binding", "policy-api:", "other-api:", "missing environment binding", true},
		{"denied", "policy.example.invalid", "outside.invalid", "unauthorized", true},
		{"credentials", "policy.example.invalid", "user:secret@policy.example.invalid", "unauthorized", true},
		{"provider", "provider: url", "provider: dns", "unsupported provider", true},
		{"duplicate", "id: policies", "id: customer", "duplicate node", false},
		{"reserved", "id: policies", "id: request", "reserved", false},
		{"script", "type: call", "type: script", "unsupported node", false},
		{"unknown", "type: call", "type: call\n      script: unsafe", "unknown field", false},
		{"duplicate key", "type: call", "type: call\n      type: jq", "duplicate key", false},
		{"version", "boxer/v1", "boxer/v2", "expected boxer/v1", false},
		{"path", "/customers/{id}/policies", "/customers/{key}/policies", "missing path input", false},
		{"nonstring", "x: 240", "1: 240", "string key", false},
		{"infinite", "x: 240", "x: .inf", "JSON number", false},
		{"mode", "single", "many", "unsupported jq mode", false},
		{"jq", "id: .customer.id", "id: (", "invalid jq syntax", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := flow, env
			if tc.environment {
				b = strings.Replace(b, tc.from, tc.to, 1)
			} else {
				a = strings.Replace(a, tc.from, tc.to, 1)
			}
			f, err := Parse[Flow]("composition.yaml", []byte(a))
			if err == nil {
				var e *Document[Environment]
				e, err = Parse[Environment]("environment.yaml", []byte(b))
				if err == nil {
					err = Validate(f, e, sandbox)
				}
			}
			var d *Diagnostic
			if !errors.As(err, &d) || d.Line == 0 || d.Column == 0 || d.Target != "go" || d.Field == "" || d.File == "" || !strings.Contains(d.Reason, tc.reason) || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
			t.Log(err)
		})
	}
}
func TestJQ(t *testing.T) {
	for _, tc := range []struct {
		expr, mode string
		want       any
		failure    string
	}{
		{"null", "single", nil, ""}, {"[]", "single", []any{}, ""}, {"empty", "single", nil, "no jq"},
		{"empty", "first", nil, "no jq"}, {"empty", "array", []any{}, ""},
		{"1,2", "single", nil, "multiple"}, {"1,2", "array", []any{1, 2}, ""}, {"1,error(\"ignored\")", "first", 1, ""},
		{"1,error(\"secret\")", "array", nil, "evaluation failed"}, {"1 + \"a\"", "single", nil, "evaluation failed"},
		{"9007199254740993 + 1", "single", 9007199254740994, ""},
		{".items + [1]", "single", []any{1}, ""}, {"repeat(1)", "array", nil, "limit exceeded"},
	} {
		t.Run(tc.mode+"/"+tc.expr, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			got, err := RunJQ(ctx, tc.expr, tc.mode, map[string]any{"items": []any{}}, 2)
			if tc.failure != "" {
				if err == nil || !strings.Contains(err.Error(), tc.failure) || got != nil {
					t.Fatal(got, err)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, err)
			}
		})
	}
}
func TestStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := RunJQ(ctx, "repeat(1) | empty", "single", nil, 1); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := RunJQ(ctx, ".", "single", nil, 1); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSuiteReferences(t *testing.T) {
	f, err := Parse[Flow]("composition.yaml", []byte(example(t, "composition")))
	if err != nil {
		t.Fatal(err)
	}
	e, err := Parse[Environment]("environment.yaml", []byte(example(t, "environment")))
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(f, e, nil); err == nil {
		t.Fatal("missing destination policy accepted")
	}
	for from, to := range map[string]string{"sandbox": "missing", "composition: customer-overview": "composition: missing", "customer:": "missing:", "policies: {count": "missing: {count"} {
		data := strings.Replace(example(t, "tests"), from, to, 1)
		s, err := Parse[Suite]("tests.yaml", []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		if err = ValidateSuite(s, f, e); err == nil {
			t.Fatal("accepted missing reference", from)
		}
	}
}

func TestUnused(t *testing.T) {
	data := strings.Replace(example(t, "composition"), "body: compose", "body: customer.body", 1)
	f, err := Parse[Flow]("composition.yaml", []byte(data))
	if err != nil {
		t.Fatal(err)
	}
	e, err := Parse[Environment]("environment.yaml", []byte(example(t, "environment")))
	if err != nil {
		t.Fatal(err)
	}
	warnings, err := ValidateWithWarnings(f, e, sandbox)
	if err != nil || len(warnings) != 2 || warnings[0].Node != "policies" || warnings[0].Line == 0 || warnings[1].Node != "compose" {
		t.Fatal(warnings, err)
	}
	c := Case{Request: Endpoint{"GET", "/customers/A%2FB/overview"}, Mocks: map[string][]Reply{"customer": {{Status: 200, Body: "ok"}}}}
	got, err := Simulate(f, e, c)
	if err != nil || got.Body != "ok" {
		t.Fatal(got, err)
	}
	f.Spec.Nodes[3].After = []string{"policies"}
	if _, err := Simulate(f, e, c); err == nil || !strings.Contains(err.Error(), "policies: mock sequence exhausted") {
		t.Fatal(err)
	}
}
