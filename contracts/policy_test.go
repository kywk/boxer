package contracts

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestDynamicTargets(t *testing.T) {
	p := b01(t, "https://gateway")
	t.Setenv("BOXER_DIRECT_ROOTS", "https://one, https://two:443/")
	p.Steps = []Step{{ID: "_z9", Method: "GET", URL: "https://two:443/v_2/orders-1/{id}"}}
	p.Response.Body = json.RawMessage(`"$_z9.data.value"`)
	if err := p.ValidateExecutable(); err != nil {
		t.Fatal(err)
	}
	s := p.Steps[0]
	for _, u := range []string{"https://two:443.evil/a", "https://two:443@one/a", "https://one", "https://one/", "https://one//x", "https://one/..", "https://one/%2F", "https://one/a.b", "https://one/{id}/{id}", "https://one/{id}x", "https://one/x#y", "https://one/x?y"} {
		p.Steps[0].URL = u
		if p.ValidateExecutable() == nil {
			t.Errorf("accepted %s", u)
		}
	}
	p.Steps[0] = s
	for _, id := range []string{"9x", "a-b", "a.b", strings.Repeat("a", 65)} {
		step := s
		step.ID = id
		p.Steps = append([]Step{s}, step)
		if p.ValidateExecutable() == nil {
			t.Errorf("accepted %s", id)
		}
	}
	p.Steps = []Step{s}
	for i := 1; i <= 30; i++ {
		step := s
		step.ID = fmt.Sprintf("item%d", i)
		p.Steps = append(p.Steps, step)
		if i >= 29 && (p.ValidateExecutable() == nil) != (i == 29) {
			t.Fatal(len(p.Steps))
		}
	}
	for _, kind := range []string{"oauth2", "mtls", "unknown", "api-key", "basic", "pass-through"} {
		p.Steps = []Step{s}
		p.Steps[0].CredentialRef = "ref"
		t.Setenv("BOXER_CREDENTIAL_PROFILES", fmt.Sprintf(`[{"id":"ref","type":%q,"name":"test","root":"https://two:443","header":"Host"}]`, kind))
		if p.ValidateExecutable() == nil {
			t.Errorf("accepted %s", kind)
		}
	}
}

func TestDynamicBindings(t *testing.T) {
	var calls atomic.Int32
	var expectedKey atomic.Value
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		auth := r.Header.Get("Authorization")
		api := r.Header.Get("X-Test-Key")
		if r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("forwarded input")
		}
		switch r.RequestURI {
		case "/first":
			if auth != "" || api != "" {
				t.Error("leak")
			}
		case "/second/A%2BB":
			if auth != "caller" || api != "" {
				t.Error("pass-through")
			}
		case "/third":
			if auth != "" || api != expectedKey.Load().(string) {
				t.Error("api-key")
			}
		case "/fourth":
			u, v, ok := r.BasicAuth()
			if !ok || u != "test" || v != "fixture" || api != "" {
				t.Error("basic")
			}
		default:
			t.Error("unexpected path")
		}
		fmt.Fprint(w, `{"data":{"ok":false}}`)
	}))
	defer upstream.Close()
	p := b01(t, "https://gateway")
	t.Setenv("BOXER_DIRECT_ROOTS", upstream.URL)
	var list []profile
	p.Steps = nil
	for i, id := range []string{"first", "second", "third", "fourth"} {
		path := "/" + id
		pr := profile{ID: id, Name: id, Root: upstream.URL, Type: []string{"none", "pass-through", "api-key", "basic"}[i]}
		switch i {
		case 1:
			path += "/{id}"
		case 2:
			pr.Header = "X-Test-Key"
			pr.SecretRef = "BOXER_TEST_KEY"
		case 3:
			pr.SecretRef = "BOXER_TEST_PAIR"
		}
		list = append(list, pr)
		p.Steps = append(p.Steps, Step{ID: id, Method: "GET", URL: upstream.URL + path, CredentialRef: id})
	}
	p.Response.Body = json.RawMessage(`"$fourth.data.ok"`)
	raw, _ := json.Marshal(list)
	t.Setenv("BOXER_CREDENTIAL_PROFILES", string(raw))
	t.Setenv("BOXER_TEST_PAIR", "test:fixture")
	handler, err := NewHandler(p)
	if err != nil {
		t.Fatal(err)
	}
	run := func(key string, status, count int) {
		t.Helper()
		expectedKey.Store(key)
		t.Setenv("BOXER_TEST_KEY", key)
		calls.Store(0)
		r := httptest.NewRequest("GET", "/route/A+B?ignored", nil)
		r.SetPathValue("id", "A+B")
		r.Header.Set("Authorization", "caller")
		r.Header.Set("Cookie", "ignored")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status || int(calls.Load()) != count || status == 200 && w.Body.String() != "false" {
			t.Fatalf("status %d calls %d", w.Code, calls.Load())
		}
	}
	run("initial", 200, 4)
	run("rotated", 200, 4)
	run("", 500, 0)
	run("x\r\ny", 500, 0)
	t.Setenv("BOXER_CREDENTIAL_PROFILES", strings.ReplaceAll(string(raw), upstream.URL, "https://gateway"))
	run("rotated", 500, 0)
	t.Setenv("BOXER_CREDENTIAL_PROFILES", string(raw))
	t.Setenv("BOXER_DIRECT_ROOTS", "")
	run("rotated", 500, 0)
}
