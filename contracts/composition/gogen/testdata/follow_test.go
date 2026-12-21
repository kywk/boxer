package api_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"example.org/api"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFollow(t *testing.T) {
	hits := 0
	handler, err := api.NewFollow(api.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		hits++
		if r.Header.Get("X-Request-ID") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Fatal("credentials leaked")
		}
		status, body := 201, `{"id":"A"}`
		if hits == 1 {
			if r.Method != "POST" || r.URL.String() != "https://example.invalid/base/items?a=1" {
				t.Fatal(r)
			}
		} else {
			deadline, ok := r.Context().Deadline()
			if !ok || time.Until(deadline) > 500*time.Millisecond || r.Method != "GET" || r.URL.String() != "https://example.invalid/base/details/A" || r.Header.Get("Accept") != "application/json" {
				t.Fatal(r)
			}
			status, body = 200, `{"ok":true}`
			if hits == 2 {
				status, body = 503, ""
			}
		}
		return &http.Response{StatusCode: status, Header: http.Header{"Set-Cookie": {"secret"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/items?a=1&access_token=private", strings.NewReader("{}"))
	for _, key := range []string{"Authorization", "Cookie", "X-Api-Key", "X-Request-ID"} {
		req.Header.Set(key, "secret")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if hits != 3 || w.Code != 201 || w.Header().Get("Set-Cookie") != "" || w.Body.String() != `{"ok":true}` {
		t.Fatalf("hits=%d response=%d %s", hits, w.Code, w.Body)
	}
}

func TestCallLimit(t *testing.T) {
	hits := 0
	handler, err := api.NewBudget(api.Config{Transport: transport(func(r *http.Request) (*http.Response, error) {
		hits++
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(`{"secret":"private"}`))}, nil
	})})
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "/budget", nil))
	var body map[string]string
	if hits != 1 || w.Code != 500 || w.Header().Get("Content-Type") != "application/json" ||
		json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 2 || body["code"] != "BOXER_LIMIT_EXCEEDED" || body["requestId"] == "" {
		t.Fatalf("hits=%d response=%d %s", hits, w.Code, w.Body)
	}
}
