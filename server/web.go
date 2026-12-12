package main

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"
)

// Serve only the Editor build. In particular never route API misses to index.html.
func withEditor(api http.Handler, folder string) (http.Handler, error) {
	if folder == "" {
		return api, nil
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	if info, err := root.Stat("index.html"); err != nil || !info.Mode().IsRegular() {
		root.Close()
		return nil, errors.New("BOXER_WEB_ROOT requires a built editor")
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", api)
	serve := func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		if name != "index.html" && name != "favicon.svg" && !strings.HasPrefix(name, "assets/") ||
			!fs.ValidPath(name) || strings.ContainsAny(name, "\\:") {
			http.NotFound(w, r)
			return
		}
		f, err := root.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, name, info.ModTime(), f)
	}
	mux.HandleFunc("GET /{$}", serve)
	mux.HandleFunc("GET /assets/", serve)
	mux.HandleFunc("GET /favicon.svg", serve)
	return mux, nil
}
