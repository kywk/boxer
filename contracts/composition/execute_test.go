package composition

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func documents(t *testing.T, settings, nodes string) (*Document[Flow], *Document[Environment]) {
	t.Helper()
	f, err := Parse[Flow]("test", []byte(`apiVersion: boxer/v1
kind: Composition
metadata: {name: test}
spec:
  endpoint: {method: GET, path: /}
  mode: `+settings+`
  nodes:
`+nodes))
	if err != nil {
		t.Fatal(err)
	}
	e, err := Parse[Environment]("env", []byte(example(t, "environment")))
	if err != nil {
		t.Fatal(err)
	}
	return f, e
}

const result = "    - {id: result, type: response, status: 200, inputs: {body: out}}"
const call = "    - {id: source, type: call, service: customer-api, method: GET, path: /"
const finish = "}\n    - {id: out, type: set, inputs: {value: source.body}}\n" + result

func TestProxy(t *testing.T) {
	for _, transform := range []bool{false, true} {
		pre := ""
		if transform {
			pre = `    - {id: before, type: jq, inputs: {v: request.body}, jq: '.v + 1', outputMode: single}
    - {id: send, type: service_request, inputs: {body: before}}
`
		}
		f, e := documents(t, "proxy\n  upstream: customer-api", pre+`    - {id: afterUpstream, type: jq, inputs: {v: service_response.body}, jq: '.v + 2', outputMode: single}
    - {id: result, type: response, inputs: {body: afterUpstream}}`)
		if Validate(f, e, nil) == nil {
			t.Fatal("unauthorized proxy")
		}
		count := 0
		x, err := NewExecutor(f, e, sandbox, CallFunc(func(ctx context.Context, r CallRequest) (Reply, error) {
			count++
			if !r.Proxy || r.BaseURL != e.Spec.Services["customer-api"].URL || r.Node != "service_response" {
				t.Fatal(r)
			}
			return Reply{Status: 404, Body: r.Body}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint, Body: 1})
		want := 3
		if transform {
			want++
		}
		if err != nil || got.Body != want || got.Status != 404 || count != 1 {
			t.Fatal(got, err, count)
		}
		if transform {
			f.Spec.Nodes[0].Inputs["v"] = "service_response.body"
			if Validate(f, e, sandbox) == nil {
				t.Fatal("proxy cycle")
			}
		}
	}
}

func TestCallPolicy(t *testing.T) {
	for _, tc := range []struct {
		extra   string
		samples []Reply
		repeat  bool
		want    any
		failure string
	}{
		{"", []Reply{{Status: 404, Body: "secret"}}, false, nil, "HTTP_STATUS"},
		{", successStatuses: [404]", []Reply{{Status: 404, Body: "missing"}}, false, "missing", ""},
		{", retry: {maxAttempts: 2}, timeoutMs: 10", []Reply{{Status: 200, DelayMS: 100}, {Status: 200, Body: "ok"}}, false, "ok", ""},
		{", retry: {maxAttempts: 3}, onError: default, default: cached", []Reply{{Status: 503}, {Status: 503}}, false, nil, "mock sequence exhausted"},
		{", retry: {maxAttempts: 3}, onError: default, default: cached", []Reply{{Status: 503}, {Status: 503}}, true, "cached", ""},
		{", retry: {maxAttempts: 3}", []Reply{{Status: 503, Headers: map[string]string{"Retry-After": "11"}}}, false, nil, "attempt 1"},
		{", onError: skip", []Reply{{Status: 404}}, false, nil, ""},
	} {
		f, e := documents(t, "aggregate", call+tc.extra+finish)
		got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint, Mocks: map[string][]Reply{"source": tc.samples}, RepeatLast: tc.repeat})
		if tc.failure != "" {
			if err == nil || !strings.Contains(err.Error(), tc.failure) || strings.Contains(err.Error(), "secret") {
				t.Fatal(tc.extra, err)
			}
			continue
		}
		if err != nil || got.Body != tc.want {
			t.Fatal(tc.extra, got, err)
		}
	}
}

func TestFallbackBudget(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  int
		cancel bool
		want   []string
	}{
		{"cancel", 3, true, []string{"source/1"}},
		{"limit", 2, false, []string{"source/1", "source/2"}},
		{"fallback", 3, false, []string{"source/1", "source/2", "backup/1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, e := documents(t, fmt.Sprintf("aggregate\n  maxCalls: %d", tc.limit)+handler, `    - {id: backup, type: call, method: GET, service: customer-api, path: /b}
`+call+`, retry: {maxAttempts: 2}, onError: branch, fallback: backup.body}
    - {id: out, type: merge, mode: named, inputs: {body: source.body, error: source.error, skipped: source.skipped}}
`+result)
			ctx, cancel := context.WithCancelCause(context.Background())
			defer cancel(nil)
			stop := errors.New("request canceled")
			var calls []string
			x, err := NewExecutor(f, e, sandbox, CallFunc(func(_ context.Context, r CallRequest) (Reply, error) {
				calls = append(calls, fmt.Sprintf("%s/%d", r.Node, r.Attempt))
				if tc.cancel {
					cancel(stop)
				}
				if r.Node == "backup" {
					return Reply{Status: 200, Body: "backup"}, nil
				}
				return Reply{Status: 503, Body: "secret"}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			got, err := x.Execute(ctx, Request{Endpoint: f.Spec.Endpoint})
			if !reflect.DeepEqual(calls, tc.want) {
				t.Fatalf("calls %v, want %v", calls, tc.want)
			}
			var failure *Failure
			switch {
			case tc.cancel:
				if !errors.Is(err, stop) || !reflect.DeepEqual(got, Reply{}) {
					t.Fatal(got, err)
				}
			case tc.limit == 2:
				if !errors.As(err, &failure) || failure.Code != "CALL_LIMIT" || failure.Node != "backup" || failure.Attempt != 1 || !reflect.DeepEqual(got, Reply{}) {
					t.Fatal(got, err)
				}
			default:
				want := map[string]any{"body": "backup", "skipped": false, "error": map[string]any{
					"code": "HTTP_STATUS", "category": "http", "node": "source", "status": 503, "attempt": 2, "retryable": true,
				}}
				if err != nil || got.Status != 200 || !reflect.DeepEqual(got.Body, want) {
					t.Fatal(got, err)
				}
			}
		})
	}
}

func TestEvalJQLimit(t *testing.T) {
	f, e := documents(t, "aggregate"+handler, call+`}
    - {id: first, type: call, service: customer-api, method: GET, path: /first}
    - {id: late, type: call, service: customer-api, method: GET, path: /late}
    - {id: overflow, type: jq, inputs: {v: source.body}, jq: 'range(0; .v)', outputMode: array}
    - {id: out, type: merge, mode: named, after: [first], inputs: {z: late.body, a: overflow}}
`+result)
	var calls []string
	x, err := NewExecutor(f, e, sandbox, CallFunc(func(_ context.Context, r CallRequest) (Reply, error) {
		calls = append(calls, r.Node)
		return Reply{Status: 200, Body: 1025}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "JQ_LIMIT" || failure.Node != "overflow" || !reflect.DeepEqual(got, Reply{}) || !reflect.DeepEqual(calls, []string{"first", "source"}) {
		t.Fatal(got, err, calls)
	}
}

func TestDataFlow(t *testing.T) {
	nodes := `    - {id: a, type: static, value: {id: 1}}
    - {id: b, type: static, value: {kind: ok}}
    - {id: joined, type: merge, mode: object, branches: [a,b]}
    - {id: checked, type: validation, inputs: {value: joined}, schema: {type: object, required: [id], properties: {id: {type: integer}}}}
    - {id: unused, type: call, method: GET, service: customer-api, path: /}
    - {id: selected, type: branch, jq: '.v.id == 1', inputs: {v: checked}, then: checked, else: unused.body}
    - {id: out, type: switch, jq: '.v.kind', inputs: {v: selected}, cases: {ok: selected}, else: unused.body}
` + result
	for from, want := range map[string]string{"integer": "$.id", ".v.id == 1": "expected boolean", "unchanged": ""} {
		f, e := documents(t, "aggregate", strings.Replace(nodes, from, map[string]string{"integer": "string", ".v.id == 1": "1"}[from], 1))
		got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint})
		if want != "" {
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatal(err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got.Body, map[string]any{"id": 1, "kind": "ok"}) {
			t.Fatal(got, err)
		}
	}
}

func TestOrderedCollection(t *testing.T) {
	for _, nodes := range []string{
		`    - {id: out, type: forEach, inputs: {items: request.body}, concurrency: 2, onError: settled, service: customer-api, method: GET, path: '/{item}'}
`,
		`    - {id: a, type: call, service: customer-api, method: GET, path: /a}
    - {id: b, type: call, service: customer-api, method: GET, path: /b}
    - {id: out, type: allSettled, branches: [a.body,b.body,a.body]}
`} {
		f, e := documents(t, "aggregate", nodes+result)
		var count atomic.Int32
		done := make(chan struct{})
		x, err := NewExecutor(f, e, sandbox, CallFunc(func(ctx context.Context, r CallRequest) (Reply, error) {
			count.Add(1)
			if r.Path == "/b" {
				close(done)
				return Reply{}, errors.New("secret")
			}
			select {
			case <-done:
				return Reply{Status: 200, Body: "first"}, nil
			case <-ctx.Done():
				return Reply{}, ctx.Err()
			}
		}))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		got, err := x.Execute(ctx, Request{Endpoint: f.Spec.Endpoint, Body: []any{"a", "b"}})
		cancel()
		if err != nil || count.Load() != 2 {
			t.Fatal(got, err, count.Load())
		}
		rows := got.Body.([]any)
		if rows[0].(map[string]any)["value"] != "first" || rows[1].(map[string]any)["status"] != "rejected" || strings.Contains(fmt.Sprint(rows), "secret") {
			t.Fatal(rows)
		}
		if strings.Contains(nodes, "forEach") {
			_, err = x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint, Body: make([]any, 21)})
			if err == nil || !strings.Contains(err.Error(), "ITEM_LIMIT") || count.Load() != 2 {
				t.Fatal(err)
			}
		}
	}
}

func TestRejectPolicies(t *testing.T) {
	for _, nodes := range []string{
		call + ", requiredEffect: true, onError: skip" + finish,
		call + ", timeoutMs: 3001" + finish,
		call + ", retry: {maxAttempts: 4}" + finish,
		strings.Replace(call, "GET", "POST", 1) + ", retry: {maxAttempts: 2}" + finish,
		call + ", onError: branch, fallback: source.body" + finish,
		"    - {id: out, type: parallel, mode: race, branches: [request.body]}\n" + result,
	} {
		f, e := documents(t, "aggregate", nodes)
		if Validate(f, e, sandbox) == nil {
			t.Fatal(nodes)
		}
	}
}

func TestItemPolicies(t *testing.T) {
	for _, tc := range []struct {
		extra string
		want  []any
	}{
		{", onError: skip", []any{1, 3}},
		{", onError: default, default: 0", []any{1, 0, 3}},
		{"", nil},
	} {
		f, e := documents(t, "aggregate", `    - {id: out, type: forEach, inputs: {items: request.body}, jq: '.item + 1'`+tc.extra+"}\n"+result)
		got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint, RequestBody: []any{0, "bad", 2}})
		if tc.want == nil {
			if err == nil {
				t.Fatal(got)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(got.Body, tc.want) {
			t.Fatal(got, err)
		}
	}
	f, e := documents(t, "aggregate", `    - {id: out, type: forEach, inputs: {items: request.body}, service: customer-api, path: '/{item}', method: GET, concurrency: 2}
`+result)
	got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint, RequestBody: []any{"A", "B"}, Mocks: map[string][]Reply{"out": {{Status: 200, Body: "a", DelayMS: 10}, {Status: 200, Body: "b"}}}})
	if err != nil || !reflect.DeepEqual(got.Body, []any{"a", "b"}) {
		t.Fatal(got, err)
	}
}

func TestHardStops(t *testing.T) {
	f, e := documents(t, "aggregate\n  timeoutMs: 30", call+", onError: default, default: cached"+finish)
	for _, cause := range []error{ErrResponseTooLarge, context.DeadlineExceeded} {
		x, err := NewExecutor(f, e, sandbox, CallFunc(func(ctx context.Context, r CallRequest) (Reply, error) {
			if cause == context.DeadlineExceeded {
				<-ctx.Done()
			}
			return Reply{}, cause
		}))
		if err != nil {
			t.Fatal(err)
		}
		_, err = x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint})
		if cause == ErrResponseTooLarge {
			if err == nil || !strings.Contains(err.Error(), "BODY_LIMIT") {
				t.Fatal(err)
			}
		} else if !errors.Is(err, cause) {
			t.Fatal(err)
		}
	}
}

func TestSharedConcurrency(t *testing.T) {
	f, e := documents(t, "aggregate\n  maxConcurrent: 1", `    - {id: batch, type: forEach, inputs: {items: request.body}, service: customer-api, method: GET, path: '/{item}', concurrency: 3}
    - {id: another, type: call, service: customer-api, method: GET, path: /other}
    - {id: out, type: parallel, branches: [batch, another.body]}
`+result)
	var active, total atomic.Int32
	x, err := NewExecutor(f, e, sandbox, CallFunc(func(ctx context.Context, r CallRequest) (Reply, error) {
		if active.Add(1) > 1 {
			t.Error("concurrency limit exceeded")
		}
		defer active.Add(-1)
		total.Add(1)
		return Reply{Status: 200, Body: r.Path}, wait(ctx, time.Millisecond)
	}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint, Body: []any{1, 2, 3}})
	if err != nil || total.Load() != 4 || !reflect.DeepEqual(got.Body, []any{[]any{"/1", "/2", "/3"}, "/other"}) {
		t.Fatal(got, err)
	}
}

func TestMergeModes(t *testing.T) {
	const inputs = `    - {id: a, type: static, value: [{id: 1, x: true}]}
    - {id: b, type: static, value: [{id: 1, y: false}]}
    - {id: rows, type: merge, mode: byKey, key: id, branches: [a,b]}
    - {id: list, type: merge, mode: array, branches: [a,b]}
    - {id: out, type: merge, mode: named, inputs: {rows: rows, list: list}}
`
	f, e := documents(t, "aggregate", inputs+result)
	got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint})
	if err != nil {
		t.Fatal(err)
	}
	m := got.Body.(map[string]any)
	if !reflect.DeepEqual(m["rows"], []any{map[string]any{"id": 1, "x": true, "y": false}}) || !reflect.DeepEqual(m["list"], []any{map[string]any{"id": 1, "x": true}, map[string]any{"id": 1, "y": false}}) {
		t.Fatal(m)
	}
}

func TestSimulateTraceCallLimit(t *testing.T) {
	f, e := documents(t, "aggregate\n  maxCalls: 1", call+"private, retry: {maxAttempts: 2, safe: true}"+finish)
	_, calls, err := SimulateWithTrace(f, e, Case{Request: f.Spec.Endpoint, Mocks: map[string][]Reply{"source": {{Status: 503, Body: "secret"}}}})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "CALL_LIMIT" || !reflect.DeepEqual(calls, []MockCall{{Node: "source", Attempt: 1, Index: -1}}) {
		t.Fatalf("calls=%v err=%v", calls, err)
	}
}
