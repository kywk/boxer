package contracts

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const nestedID = "12345678-1234-4234-8234-123456789abc"

func TestBudgetWire(t *testing.T) {
	key := []byte(strings.Repeat("z", 32))
	now := time.UnixMilli(1800000000000)
	end := now.Add(3 * time.Second)
	const wire = "v1:" + nestedID + ":2:12:1800000003000:378dd669f4bd1891eff2812186486c92bfbd80df565293fb64331d20edfd0890"
	if signedBudget(key, nestedID, budget{2, 12, end}) != wire {
		t.Fatal("wire mismatch")
	}
	for i, raw := range []string{wire, "", wire + ", " + wire, wire[:len(wire)-1] + "1", signedBudget(key, nestedID, budget{3, 6, end}), signedBudget(key, nestedID, budget{2, 13, end}), signedBudget(key, nestedID, budget{1, 1, end}), signedBudget(key, nestedID, budget{2, 12, now}), signedBudget(key, nestedID, budget{2, 12, end.Add(time.Millisecond)})} {
		if _, ok := incomingBudget(http.Header{budgetHeader: {raw}}, nestedID, key, now); ok != (i == 0) {
			t.Errorf("case %d", i)
		}
	}
}

func TestNestingPolicy(t *testing.T) {
	p := b01(t, "https://gateway")
	p.Steps[0].NestedFlowID = nestedID
	t.Setenv("BOXER_NESTING_ENABLED", "0")
	if p.ValidateExecutable() == nil {
		t.Fatal("disabled")
	}
	t.Setenv("BOXER_NESTING_ENABLED", "1")
	for _, key := range []string{"", strings.Repeat("z", 31), strings.Repeat("é", 32)} {
		t.Setenv(nestingKeyEnv, key)
		if p.ValidateExecutable() != nil {
			t.Fatal("control plane requires key")
		}
		if _, err := NewHandler(p); err == nil {
			t.Fatal("invalid runtime key")
		}
	}
	t.Setenv("BOXER_DIRECT_ROOTS", "https://direct")
	p.Steps[0].URL = "https://direct/test"
	if p.ValidateExecutable() == nil {
		t.Fatal("direct root")
	}
	p = b01(t, "http://gateway")
	p.Steps[0].NestedFlowID = nestedID
	if p.ValidateExecutable() == nil {
		t.Fatal("plaintext")
	}
	for _, pr := range []profile{{Type: "api-key", SecretRef: "TEST", Header: "x-boxer-budget"}, {Type: "api-key", SecretRef: nestingKeyEnv}} {
		if _, err := pr.bind("https://gateway", nil); err == nil {
			t.Fatal("reserved credential")
		}
	}
}

func TestNestedExecution(t *testing.T) {
	t.Setenv("BOXER_NESTING_ENABLED", "1")
	t.Setenv(nestingKeyEnv, strings.Repeat("z", 32))
	key := runtimeKey()
	var calls atomic.Int32
	var transient atomic.Bool
	var deadline atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.HasSuffix(r.URL.Path, "/policies") {
			if r.Header.Values(budgetHeader) != nil {
				t.Error("budget leaked")
			}
			fmt.Fprint(w, `{"items":[]}`)
			return
		}
		now := time.Now()
		b, ok := incomingBudget(r.Header, nestedID, key, now)
		if !ok || r.Header.Get("Authorization") != "caller" {
			t.Error("signature or auth")
		}
		if parent := deadline.Load(); parent != 0 {
			if b.depth != 3 || b.limit != 5 || b.deadline.UnixMilli() != parent {
				t.Error("parent bound")
			}
		} else if b.depth != 2 || b.limit != 12 || b.deadline.After(now.Add(2*time.Second)) {
			t.Error("step bound")
		}
		if transient.Load() {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "{}")
	}))
	defer server.Close()
	p := b01(t, server.URL)
	p.FlowID = "12345678-1234-4234-8234-123456789def"
	p.Steps[0].NestedFlowID = nestedID
	p.Steps[0].CredentialRef = "pass"
	p.Steps[0].TimeoutMs = 2000
	p.Steps[0].MaxAttempts = 3
	p.Steps[0].DelayMs = 1
	t.Setenv("BOXER_CREDENTIAL_PROFILES", fmt.Sprintf(`[{"id":"pass","name":"test","type":"pass-through","root":%q}]`, server.URL))
	p.Program = []byte(`[{"op":"fork","strategy":"all","branches":[[{"op":"call","step":"customer"}],[{"op":"call","step":"policies"}]]}]`)
	run := func(status, count int, headers ...string) {
		t.Helper()
		calls.Store(0)
		h, err := NewHandler(p)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("GET", "/customers/a/overview", nil)
		req.Header.Set("Authorization", "caller")
		for _, raw := range headers {
			req.Header.Add(budgetHeader, raw)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status || int(calls.Load()) != count {
			t.Fatalf("status %d calls %d body %s", w.Code, calls.Load(), w.Body)
		}
	}
	run(200, 2)
	end := time.Now().Add(time.Second)
	deadline.Store(end.UnixMilli())
	raw := signedBudget(key, p.FlowID, budget{2, 12, end})
	run(200, 2, raw)
	run(400, 0, raw, raw)
	run(400, 0, signedBudget(key, nestedID, budget{2, 12, end}))
	run(400, 0, "")
	p.Program = nil
	run(500, 0, signedBudget(key, p.FlowID, budget{3, 5, end}))
	transient.Store(true)
	run(500, 2, raw)
	deadline.Store(0)
	run(500, 2)
}
