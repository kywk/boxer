package contracts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

func b01(t *testing.T, root string) Plan {
	t.Helper()
	raw, err := os.ReadFile("fixtures/b01.json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParsePlan([]byte(strings.ReplaceAll(string(raw), "http://gateway", root)))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BOXER_GATEWAY_URL", root)
	return p
}

func TestApprovedOnly(t *testing.T) {
	for _, root := range []string{"", "file://gateway", "http://user@gateway", "https://gateway:0", "http://gateway:65536", "http://gateway/base", "http://gateway?x", "http://gateway#f"} {
		if b01(t, root).ValidateExecutable() == nil {
			t.Errorf("allowed %q", root)
		}
	}
	for i, change := range []func(*Plan){
		func(p *Plan) { p.Steps[0].Method = "POST" },
		func(p *Plan) { p.Steps[1].URL += "?x" },
		func(p *Plan) { p.Steps[0].URL = "https://gateway.other/customers/{id}" },
		func(p *Plan) { p.Steps[1].ID = "customer" },
		func(p *Plan) { p.Steps = p.Steps[:1] },
		func(p *Plan) { p.Response.Headers["Set-Cookie"] = "x" },
		func(p *Plan) { p.Response.Headers["X-Boxer-Test"] = "bad\r\n" },
		func(p *Plan) { p.Response.Body = json.RawMessage(`{"x":"$request"}`) },
	} {
		p := b01(t, "https://gateway")
		change(&p)
		if _, err := NewHandler(p); err == nil {
			t.Errorf("accepted mutation %d", i)
		}
	}
	for _, headers := range []string{`null`, `{"x":null}`, `{"a":"b","a":"c"}`} {
		if _, err := ParsePlan([]byte(strings.Replace(sample, `"status"`, `"headers":`+headers+`,"status"`, 1))); err == nil {
			t.Fatal(headers)
		}
	}
}

func TestHandler(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Method != "GET" || r.URL.RawQuery != "" || r.Header.Get("Authorization")+r.Header.Get("Cookie")+r.Header.Get("Apikey") != "" {
			t.Error("unexpected request")
		}
		switch r.RequestURI {
		case "/customers/C%20001":
			if n != 1 {
				t.Error("order")
			}
			fmt.Fprint(w, `{"id":"C 001"}`)
		case "/customers/C%20001/policies":
			if n != 2 {
				t.Error("order")
			}
			fmt.Fprint(w, `{"items":[]}`)
		case "/customers/redirect":
			http.Redirect(w, r, "/private", 302)
		case "/customers/large":
			fmt.Fprint(w, strings.Repeat(" ", maxBody)+"{}")
		case "/customers/slow":
			<-r.Context().Done()
		case "/customers/null":
			w.WriteHeader(204)
		case "/customers/null/policies":
			fmt.Fprint(w, `{"items":null}`)
		case "/customers/missing", "/customers/missing/policies":
			fmt.Fprint(w, "{}")
		default:
			http.Error(w, "private", 503)
		}
	}))
	defer server.Close()
	p := b01(t, server.URL)
	handler, err := NewHandler(p)
	if err != nil {
		t.Fatal(err)
	}
	p.Steps[0].URL = ""
	p.Response.Headers["X-Boxer-Test"] = "changed"
	for _, tc := range []struct {
		id           string
		status, want int
		body         string
	}{
		{"C%20001", 200, 2, `{"customer":{"id":"C 001"},"policies":[]}`},
		{"null", 200, 2, `{"customer":null,"policies":null}`},
		{"%2e%2e", 400, 0, ""}, {"%2F", 400, 0, ""}, {"%252F", 400, 0, ""},
		{"redirect", 502, 1, ""}, {"large", 502, 1, ""}, {"fail", 502, 1, ""}, {"missing", 500, 2, ""}, {"slow", 504, 1, ""},
	} {
		calls.Store(0)
		r := httptest.NewRequest("GET", "/customers/"+tc.id+"/overview?q=private", nil)
		for _, name := range []string{"Cookie", "Authorization", "Apikey"} {
			r.Header.Set(name, "private")
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != tc.status || int(calls.Load()) != tc.want {
			t.Errorf("%s status %d calls %d", tc.id, w.Code, calls.Load())
		}
		if tc.status == 200 {
			if w.Header().Get("X-Boxer-Test") != "overview" || w.Body.String() != tc.body {
				t.Error(w.Body.String())
			}
		} else {
			var e map[string]string
			if json.Unmarshal(w.Body.Bytes(), &e) != nil || len(e) != 2 || e["requestId"] == "" || e["code"] == "" || strings.Contains(w.Body.String(), "private") {
				t.Error(w.Body.String())
			}
		}
	}
}
