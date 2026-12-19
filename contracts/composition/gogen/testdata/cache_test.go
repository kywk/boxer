package api_test

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"example.org/api"
)

func TestIsolation(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	h, err := api.NewRouter(api.Config{})
	if err != nil {
		t.Fatal(err)
	}
	check := func(path, id, value string, status int, want string) {
		t.Helper()
		r := httptest.NewRequest("GET", path, strings.NewReader(value))
		r.Header.Set("X-Request-ID", "secret-id")
		r.Header.Set("X-User-ID", "tenant/a")
		r.Header.Set("Authorization", "Bearer secret")
		if id != "" {
			r = r.WithContext(api.WithCacheIdentity(r.Context(), id))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || strings.TrimSpace(w.Body.String()) != want || w.Header().Get("Set-Cookie") != "" || status == 403 && w.Header().Get("X-Code") != "CACHE" {
			t.Fatalf("%s %s: %d %s %v", path, id, w.Code, w.Body, w.Header())
		}
	}
	check("/remember", "tenant/a", `"secret-a"`, 200, "null")
	check("/remember", "tenant/b", `"secret-b"`, 200, "null")
	check("/remember", "", "null", 403, `"read"`)
	check("/unsafe", "", "null", 502, "invalid result header")
	check("/unsafe", "tenant/a", "null", 200, "null")
	check("/remember", "tenant/a", "null", 200, `"secret-a"`)
	check("/remember", "tenant/b", "null", 200, `"secret-b"`)
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte("secret-id")))[:32]
	if strings.Contains(logs.String(), "secret") || !strings.Contains(logs.String(), hash) || !strings.Contains(logs.String(), "[REDACTED]") {
		t.Fatal(logs.String())
	}
}
