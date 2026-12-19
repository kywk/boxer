package consumer

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"example.org/api"
)

func TestRoutes(t *testing.T) {
	var hits atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/customers/1":
			io.WriteString(w, `{"id":"1","name":"Alice"}`)
			return
		case "/customers/1/policies":
			io.WriteString(w, `{"items":[]}`)
			return
		}
		hits.Add(1)
		body, err := io.ReadAll(r.Body)
		want := map[string]string{"POST": `{"id":1}`, "PUT": "raw input"}
		if err != nil || r.RequestURI != "/base/customers/1/overview?a=1" || string(body) != want[r.Method] || int64(len(body)) != r.ContentLength {
			t.Errorf("unexpected upstream %s %s %q %d %v", r.Method, r.RequestURI, body, r.ContentLength, err)
		}
		w.Header().Set("ETag", "stale")
		w.WriteHeader(404)
		io.WriteString(w, `{"id":1}`)
	}))
	defer upstream.Close()
	cfg := api.Config{Transport: upstream.Client().Transport, Services: map[string]string{"original": upstream.URL + "/base", "customer-api": upstream.URL, "policy-api": upstream.URL}}
	router, err := api.NewRouter(cfg)
	if err != nil {
		t.Fatal(err)
	}
	single, err := api.NewUpdateCustomer(cfg)
	if err != nil {
		t.Fatal(err)
	}
	aggregate, err := api.NewCustomerOverview(cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		handler      http.Handler
		method, body string
		status       int
	}{
		{router, "GET", "", 200},
		{router, "POST", `{"id":1,"private":true}`, 404},
		{router, "PUT", "raw input", 201},
		{single, "POST", `{"id":1}`, 404},
		{single, "POST", "bad json", 400},
		{aggregate, "POST", "", 405},
	} {
		req := httptest.NewRequest(tc.method, "/customers/1/overview?a=1", strings.NewReader(tc.body))
		w := httptest.NewRecorder()
		tc.handler.ServeHTTP(w, req)
		if w.Code != tc.status {
			t.Fatalf("got %d %s", w.Code, w.Body)
		}
		if tc.status == 200 && w.Body.String() != `{"activePolicies":[],"id":"1","name":"Alice"}` {
			t.Errorf("aggregate response %s", w.Body)
		}
		if tc.status == 404 || tc.status == 201 {
			if w.Body.String() != `{"customer":1}` || w.Header().Get("ETag") != "" || w.Header().Get("Content-Length") != strconv.Itoa(w.Body.Len()) {
				t.Errorf("unexpected response %v %s", w.Header(), w.Body)
			}
		}
	}
	if hits.Load() != 3 {
		t.Errorf("upstream requests %d", hits.Load())
	}
}
