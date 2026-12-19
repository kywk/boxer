package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/boxer/contracts/composition"
)

// Snapshot the compiled application at startup. No request path is ever
// resolved against the filesystem, and there is no directory or write API.
func editorAssets(dist string, source []byte) (http.Handler, error) {
	files := map[string][]byte{}
	err := filepath.WalkDir(dist, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("editor symlink refused: %s", path)
		}
		rel, err := filepath.Rel(dist, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == "." || rel == "assets" || rel == "engine" {
				return nil
			}
			return filepath.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(rel)
		asset := strings.HasPrefix(rel, "assets/") && (ext == ".js" || ext == ".css")
		engine := strings.HasPrefix(rel, "engine/") && (ext == ".js" || ext == ".wasm")
		if strings.HasPrefix(d.Name(), ".") || (rel != "index.html" && !asset && !engine) {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		files["/"+rel] = data
		return nil
	})
	if err != nil {
		return nil, err
	}
	index := files["/index.html"]
	if len(index) == 0 {
		return nil, errors.New("missing compiled frontend/b1 index.html")
	}
	csp := "default-src 'none'; base-uri 'none'; frame-ancestors 'none'; connect-src 'self'; worker-src 'self' blob:; style-src 'self' 'unsafe-inline'; img-src 'self' data:; script-src 'self' 'wasm-unsafe-eval'"
	if source != nil {
		// B1 reads its local draft before mounting. Never replace a saved draft.
		data, _ := json.Marshal(string(source))
		script := `if(localStorage.getItem("boxer:b1:local")===null)localStorage.setItem("boxer:b1:local",` + string(data) + `)`
		sum := sha256.Sum256([]byte(script))
		csp += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		script = "<script>" + script + "</script>"
		index = bytes.Replace(index, []byte("</head>"), []byte(script+"</head>"), 1)
	}
	files["/"], files["/index.html"] = index, index
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(405)
			return
		}
		data, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		switch filepath.Ext(r.URL.Path) {
		case ".wasm":
			w.Header().Set("Content-Type", "application/wasm")
		case ".js":
			w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		name := r.URL.Path
		if name == "/" {
			name = "index.html"
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	}), nil
}

func editor(args []string) (int, error) {
	flags := flag.NewFlagSet("editor", flag.ContinueOnError)
	dist := flags.String("dist", "frontend/b1/dist", "compiled frontend/b1 directory")
	addr := flags.String("addr", "127.0.0.1:0", "loopback address")
	var file string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		file, args = args[0], args[1:]
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, nil
	}
	if flags.NArg() != 0 {
		return 2, errors.New("editor [FLOW] [--dist DIR] [--addr IP:PORT]")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return 2, errors.New("editor requires a loopback IP")
	}
	var data []byte
	if file != "" {
		info, err := os.Lstat(file)
		if err != nil {
			return 1, err
		}
		if !info.Mode().IsRegular() {
			return 2, errors.New("expected a regular flow file")
		}
		data, err = os.ReadFile(file)
		if err != nil {
			return 1, err
		}
		if _, err = composition.Parse[composition.Flow](file, data); err != nil {
			return invalid(err, "editor")
		}
	}
	app, err := editorAssets(*dist, data)
	if err != nil {
		return 1, fmt.Errorf("build frontend/b1 with npm run build or set --dist: %w", err)
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return 1, err
	}
	origin := ln.Addr().String()
	server := http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != origin {
			http.Error(w, "invalid host", 403)
			return
		}
		app.ServeHTTP(w, r)
	})}
	fmt.Println("http://" + origin)
	return 1, server.Serve(ln)
}
