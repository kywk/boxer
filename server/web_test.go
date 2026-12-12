package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestEditorMount(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"index.html", "outside.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("Boxer"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	h, err := withEditor(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
	}), dir)
	if err != nil {
		t.Fatal(err)
	}
	for route, want := range map[string]int{"/?workspaceId=demo": 200, "/api/v1/workspaces": 401, "/outside.txt": 404, "/assets/": 404} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", route, nil))
		if w.Code != want {
			t.Errorf("%s: got %d, want %d", route, w.Code, want)
		}
	}
}
