package contracts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func serveProgram(t *testing.T, p Plan, status int, want string) {
	t.Helper()
	h, err := NewHandler(p)
	if err != nil {
		t.Fatal(err, string(p.Program))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/customers/C/overview", nil))
	if w.Code != status || status == 200 && w.Body.String() != want || status != 200 && (!strings.Contains(w.Body.String(), want) || w.Header().Get("X-Boxer-Test") != "") {
		t.Fatalf("got %d %s, want %d %s", w.Code, w.Body, status, want)
	}
}

func TestProgramValidation(t *testing.T) {
	p := b01(t, "https://gateway")
	p.Response.Body = json.RawMessage(`"$x"`)
	const set = `{"op":"set","id":"x","value":true}`
	const alt = `{"op":"set","id":"y","value":false}`
	const call = `{"op":"call","step":"customer"}`
	deep := set
	for range 5 {
		deep = `{"op":"if","test":true,"then":[` + deep + `],"else":[` + alt + `]}`
	}
	var many []string
	for i := range 50 {
		many = append(many, fmt.Sprintf(`{"op":"set","id":"n%d","value":0}`, i))
	}
	for _, raw := range []string{
		"", "null", deep, strings.Join(many, ",") + "," + set, set + "," + set,
		`{"op":"set","id":"x","value":1,"extra":false}`,
		`{"op":"set","id":"x","value":"$customer"},` + call,
		`{"op":"set","id":"x","value":{"eq":[false,1]}}`,
		`{"op":"set","id":"x","value":{"count":"$item"}}`,
		call + `,{"op":"set","id":"x","value":"$customer.__proto__"}`,
		call + `,{"op":"set","id":"x","value":"$customer.0"}`,
		call + `,{"op":"set","id":"x","value":{"sum":"$customer.items"}}`,
		`{"op":"call","step":"customer","onError":[` + alt + `]},` + set,
		`{"op":"if","test":1,"then":[` + set + `],"else":[` + set + `]}`,
		`{"op":"if","test":true,"then":[` + set + `],"else":[` + alt + `]}`,
		`{"op":"switch","value":"s","cases":{"s":[` + set + `]}}`,
		`{"op":"fork","strategy":"race","branches":[[` + set + `],[` + alt + `]]}`,
		`{"op":"fork","strategy":"all","branches":[[` + set + `],[` + set + `]]}`,
		`{"op":"fork","strategy":"all","branches":[[` + set + `],[{"op":"set","id":"y","value":"$x"}]]}`,
		`{"op":"set","id":"a","value":[1]},{"op":"each","id":"x","items":"$a","concurrency":11,"do":[` + alt + `],"yield":"$item"}`,
		`{"op":"set","id":"a","value":[` + strings.Repeat("1,", 15) + `1]},{"op":"each","id":"x","items":"$a","do":[` + call + `,{"op":"call","step":"policies"}],"yield":"$item"}`,
	} {
		p.Program = json.RawMessage("[" + raw + "]")
		if p.ValidateExecutable() == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	p.Program = json.RawMessage("[" + set + "]")
	p.OnError = json.RawMessage("[" + alt + "]")
	if p.ValidateExecutable() == nil {
		t.Error("incomplete global recovery")
	}
	p.OnError = nil
	for _, bad := range []Step{{TimeoutMs: 3001}, {DelayMs: 1001}, {MaxAttempts: 4}, {MaxAttempts: -1}, {Fallback: json.RawMessage("null")}} {
		bad.ID, bad.Method, bad.URL = "customer", "GET", "https://gateway/a"
		p.Steps[0] = bad
		if p.ValidateExecutable() == nil {
			t.Error("accepted invalid step", bad)
		}
	}
	p.Steps = []Step{}
	serveProgram(t, p, 200, "true")
}

func TestProgramBranches(t *testing.T) {
	var calls atomic.Int32
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.RequestURI {
		case "/customers/A%20B":
			select {
			case <-ready:
			case <-time.After(time.Second):
				t.Error("fork did not overlap")
			}
			fmt.Fprint(w, `{"active":true,"type":"a"}`)
		case "/customers/C/policies":
			close(ready)
			fmt.Fprint(w, `{"items":[1,2]}`)
		default:
			t.Error(r.RequestURI)
		}
	}))
	defer server.Close()
	p := b01(t, server.URL)
	p.Program = json.RawMessage(`[
 {"op":"fork","strategy":"all","branches":[
 [{"op":"call","step":"customer","arg":"A B"},{"op":"set","id":"active","value":"$customer.active"}],
 [{"op":"call","step":"policies"},{"op":"set","id":"total","value":{"count":"$policies.items"}}]]},
 {"op":"if","test":{"eq":["$active",true]},"then":[{"op":"set","id":"key","value":"$customer.type"}],"else":[{"op":"set","id":"key","value":"b"}]},
 {"op":"switch","value":"$key","cases":{"a":[{"op":"set","id":"result","value":{"eq":["$total",2.0]}}]},"default":[{"op":"set","id":"result","value":false}]}
 ]`)
	p.Response.Body = json.RawMessage(`{"ok":"$result","n":"$total"}`)
	serveProgram(t, p, 200, `{"n":2,"ok":true}`)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}

func TestProgramRecovery(t *testing.T) {
	var calls atomic.Int32
	var status atomic.Int32
	status.Store(503)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if status.Load() == 0 {
			<-r.Context().Done()
			return
		}
		w.WriteHeader(int(status.Load()))
	}))
	defer server.Close()
	p := b01(t, server.URL)
	p.Response.Body = json.RawMessage(`"$customer"`)
	s := &p.Steps[0]
	s.MaxAttempts, s.DelayMs = 3, 1
	p.Program = json.RawMessage(`[{"op":"call","step":"customer"}]`)
	check := func(code int, want string, n int32) {
		t.Helper()
		calls.Store(0)
		serveProgram(t, p, code, want)
		if calls.Load() != n {
			t.Fatalf("calls %d, want %d", calls.Load(), n)
		}
	}
	check(502, "BOXER_UPSTREAM_FAILED", 3)
	status.Store(400)
	check(502, "BOXER_UPSTREAM_FAILED", 1)
	s.Optional = true
	check(200, "null", 1)
	s.Fallback = json.RawMessage("[]")
	check(200, "[]", 1)
	p.Program = json.RawMessage(`[{"op":"call","step":"customer","onError":[{"op":"set","id":"customer","value":"local"}]}]`)
	if p.ValidateExecutable() == nil {
		t.Fatal("optional and onError")
	}
	s.Optional, s.Fallback = false, nil
	check(200, `"local"`, 1)
	p.Program = json.RawMessage(`[{"op":"call","step":"customer","onError":[{"op":"call","step":"policies"},{"op":"set","id":"customer","value":"$policies"}]}]`)
	p.OnError = json.RawMessage(`[{"op":"set","id":"customer","value":"global"}]`)
	check(200, `"global"`, 2)
	p.OnError = json.RawMessage(`[{"op":"call","step":"customer"}]`)
	check(502, "BOXER_UPSTREAM_FAILED", 3)
	p.OnError = nil
	p.Program = nil
	p.Steps = p.Steps[:1]
	status.Store(0)
	s.TimeoutMs, s.MaxAttempts = 100, 2
	check(504, "BOXER_TIMEOUT", 2)
}

func TestProgramEachBudget(t *testing.T) {
	var count, calls, active, peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/customers/C" {
			items := make([]string, count.Load())
			for i := range items {
				items[i] = fmt.Sprint(i)
			}
			json.NewEncoder(w).Encode(items)
			return
		}
		current := active.Add(1)
		defer active.Add(-1)
		for old := peak.Load(); current > old && !peak.CompareAndSwap(old, current); old = peak.Load() {
		}
		if r.URL.Path == "/customers/0/policies" {
			time.Sleep(30 * time.Millisecond)
		}
		fmt.Fprint(w, strings.Split(r.URL.Path, "/")[2])
	}))
	defer server.Close()
	p := b01(t, server.URL)
	p.Response.Body = json.RawMessage(`"$out"`)
	p.OnError = json.RawMessage(`[{"op":"set","id":"out","value":null}]`)
	const each = `{"op":"each","id":"out","items":"$customer","do":[{"op":"call","step":"policies","arg":"$item"}],"yield":"$policies","concurrency":10}`
	p.Program = json.RawMessage(`[{"op":"call","step":"customer"},` + each + `]`)
	serveProgram(t, p, 200, "[]")
	count.Store(20)
	serveProgram(t, p, 200, "[0,1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19]")
	if peak.Load() < 2 || peak.Load() > 10 {
		t.Fatal(peak.Load())
	}
	count.Store(21)
	calls.Store(0)
	serveProgram(t, p, 500, "BOXER_LIMIT_EXCEEDED")
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	count.Store(20)
	calls.Store(0)
	p.Program = json.RawMessage(`[{"op":"call","step":"customer"},` + each + "," + strings.Replace(strings.Replace(each, "out", "second", 1), ":10}", ":1}", 1) + "]")
	serveProgram(t, p, 500, "BOXER_LIMIT_EXCEEDED")
	if calls.Load() != 30 {
		t.Fatal(calls.Load())
	}
}

func TestProgramInputAndDispatch(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"active":"invalid"}`)
	}))
	defer server.Close()
	p := b01(t, server.URL)
	p.Steps[0].URL = server.URL + "/static"
	p.Response.Body = json.RawMessage(`"$customer"`)
	request := func(want int, body string) {
		t.Helper()
		h, err := NewHandler(p)
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/static", nil))
		if w.Code != want || !strings.Contains(w.Body.String(), body) {
			t.Fatal(w.Code, w.Body)
		}
	}
	request(400, "BOXER_INVALID_INPUT")
	if calls.Load() != 0 {
		t.Fatal("serial input validation after dispatch")
	}
	p.Program = json.RawMessage(`[{"op":"if","test":true,"then":[{"op":"call","step":"customer"}],"else":[{"op":"call","step":"policies"},{"op":"set","id":"customer","value":null}]}]`)
	request(200, `{"active":"invalid"}`)
	p.Program = json.RawMessage(`[{"op":"call","step":"customer"},{"op":"if","test":"$customer.active","then":[{"op":"call","step":"policies"}],"else":[{"op":"set","id":"policies","value":null}]}]`)
	p.OnError = json.RawMessage(`[{"op":"set","id":"customer","value":"recovered"}]`)
	request(200, `"recovered"`)
	if calls.Load() != 2 {
		t.Fatal(calls.Load())
	}
}
