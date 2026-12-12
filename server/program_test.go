package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/boxer/contracts"
)

// During the contract rollout an older parser must fail closed.
func programContract() bool {
	_, err := contracts.ParsePlan([]byte(`{"planVersion":1,"flowId":"test","revision":1,"steps":[],"program":[{"op":"set","id":"x","value":1}],"response":{"status":200,"body":{"x":"$x"}}}`))
	return err == nil
}

func TestProgram(t *testing.T) {
	t.Setenv("BOXER_GATEWAY_URL", "http://gateway")
	d := draft{Name: "example", Trigger: trigger{"GET", "api.test", "/view/{id}"}, Steps: []step{
		{ID: "a", Ref: "customer", options: options{MaxAttempts: 2, TimeoutMs: 50, DelayMs: 10}},
		{ID: "b", Ref: "policies", options: options{Optional: true, Fallback: json.RawMessage("[]")}},
	}, Response: response{200, nil, map[string]string{"total": "$total"}},
		Program: json.RawMessage(`[{"op":"fork","strategy":"all","branches":[[{"op":"call","step":"a"}],[{"op":"call","step":"b"}]]},{"op":"set","id":"total","value":{"count":"$b"}}]`),
		OnError: json.RawMessage(`[{"op":"set","id":"total","value":-1}]`)}
	plan, err := d.compile("test", 1, "http://gateway")
	if programContract() {
		if err != nil || !strings.Contains(plan, `"onError":[`) || !strings.Contains(plan, `"fallback":[]`) || !strings.Contains(plan, `"timeoutMs":50`) {
			t.Fatal(plan, err)
		}
	} else if err == nil {
		t.Fatal("old contract must reject")
	}
	c := testCase{Mocks: map[string][]mockReply{"a": {{Status: 200, DelayMs: 60}, {Status: 204}}, "b": {{Status: 503, DelayMs: 10}}}}
	got, err := simulate(d, c)
	if err != nil || got["calls"] != 3 || got["elapsedMs"] != 60 || string(got["body"].(variables)["total"]) != "0" {
		t.Fatal(got, err)
	}
	c.Mocks["a"] = []mockReply{{Status: 400}}
	got, err = simulate(d, c)
	if err != nil || string(got["body"].(variables)["total"]) != "-1" {
		t.Fatal(got, err)
	}
	delete(c.Mocks, "b")
	if _, err = simulate(d, c); err != invalid("mocks.b") {
		t.Fatal(err)
	}
	for _, opt := range []options{{TimeoutMs: 3001}, {MaxAttempts: 4}, {DelayMs: -1}, {DelayMs: 1001}, {Fallback: json.RawMessage("null")}} {
		d.Steps[0].options = opt
		if _, err = d.compile("test", 1, "http://gateway"); err != invalid("steps.options") {
			t.Fatal(opt, err)
		}
	}
	d.Program = json.RawMessage("[" + strings.Repeat(`{"op":"set"},`, 49) + `{"op":"set"}]`)
	if checkProgram(d) == nil {
		t.Fatal("handler must count toward node limit")
	}
	d.Program = json.RawMessage(`[{"op":"call","step":"a","onError":[{"op":"include"}]}]`)
	if checkProgram(d) == nil {
		t.Fatal("nested include")
	}
}

func TestRejectSelfCall(t *testing.T) {
	err := rejectAggregates(nil, trigger{"GET", "api.test", "/view/{id}"}, map[string]binding{"self": {URL: "https://api.test/view/demo"}})
	if err != invalid("steps.aggregate") {
		t.Fatal(err)
	}
}

func TestSimulationLimits(t *testing.T) {
	s := simulation{trace: make([]object, 30)}
	if _, err := s.call(step{}, variables{}); err != invalid("limits") {
		t.Fatal(err)
	}
	s = simulation{elapsed: 9999, mocks: map[string][]mockReply{"a": {{Status: 204, DelayMs: 1}}}}
	if _, err := s.call(step{ID: "a", options: options{Optional: true}}, variables{}); err != invalid("limits.timeoutMs") {
		t.Fatal(err)
	}
}
