// Package gogen emits a standalone Go server for the B2 aggregate subset.
package gogen

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"

	"github.com/boxer/contracts/composition"
	"github.com/itchyny/gojq"
)

//go:embed *.tmpl
var sources embed.FS

var (
	modulePath = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*(/[A-Za-z0-9_][A-Za-z0-9_.-]*)*$`)
	segment    = regexp.MustCompile(`^([A-Za-z0-9_~-][A-Za-z0-9_.~-]*|\{[A-Za-z][A-Za-z0-9_]*\})$`)
)

type operation struct {
	Module, Route   string
	Calls           []composition.Node
	Services        map[string]string
	Query, Response composition.Node
}

// Write writes into an existing empty staging directory. The caller authorizes
// service destinations before generation and publishes only on success.
func Write(dir, module string, f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) error {
	if !modulePath.MatchString(module) || strings.Contains(module, "..") || strings.Contains(module+"/", "./") {
		return fmt.Errorf("invalid module path")
	}
	if f == nil || e == nil {
		return fmt.Errorf("flow and environment required")
	}
	op, err := plan(f.Spec, e.Spec)
	if err != nil {
		return err
	}
	op.Module = module
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("output directory must be empty")
	}
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"parts": func(path string) []string { return strings.Split(path[1:], "/") },
		"param": func(s string) string {
			if strings.HasPrefix(s, "{") {
				return s[1 : len(s)-1]
			}
			return ""
		},
		"key":  func(s string) string { return strings.TrimPrefix(s, "request.path.") },
		"call": func(s string) string { return strings.TrimSuffix(s, ".body") },
	}).ParseFS(sources, "*.tmpl")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Join(dir, "cmd/server"), 0755); err != nil {
		return err
	}
	for _, name := range []string{"go.mod", "go.sum", "handler.go", "cmd/server/main.go"} {
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, filepath.Base(name)+".tmpl", op); err != nil {
			return err
		}
		data := buf.Bytes()
		if strings.HasSuffix(name, ".go") {
			data, err = format.Source(data)
			if err != nil {
				return fmt.Errorf("format %s: %w", name, err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func parameters(path string) (map[string]bool, error) {
	keys := map[string]bool{}
	if !strings.HasPrefix(path, "/") {
		return nil, fmt.Errorf("expected absolute path")
	}
	for _, s := range strings.Split(path[1:], "/") {
		if !segment.MatchString(s) {
			return nil, fmt.Errorf("unsupported path segment")
		}
		if s[0] == '{' {
			key := s[1 : len(s)-1]
			if keys[key] {
				return nil, fmt.Errorf("duplicate path parameter")
			}
			keys[key] = true
		}
	}
	return keys, nil
}

func plan(f composition.Flow, e composition.Environment) (op operation, err error) {
	if f.Mode != "aggregate" || f.Endpoint.Method != "GET" {
		return op, fmt.Errorf("B2 requires aggregate GET")
	}
	op.Route = f.Endpoint.Path
	keys, err := parameters(op.Route)
	if err != nil {
		return op, err
	}
	op.Services = map[string]string{}
	ids := map[string]bool{}
	for _, n := range f.Nodes {
		if n.ID == "" || ids[n.ID] || len(n.After) > 0 || n.RequiredEffect {
			return op, fmt.Errorf("invalid ID or unsupported dependency/effect at %q", n.ID)
		}
		ids[n.ID] = true
		switch n.Type {
		case "call":
			params, err := parameters(n.Path)
			if n.Method != "GET" || err != nil || len(params) != len(n.Inputs) {
				return op, fmt.Errorf("%s: expected GET with path inputs", n.ID)
			}
			for k := range params {
				ref := n.Inputs[k]
				if !strings.HasPrefix(ref, "request.path.") || !keys[strings.TrimPrefix(ref, "request.path.")] {
					return op, fmt.Errorf("%s: invalid path input %s", n.ID, k)
				}
			}
			svc := e.Services[n.Service]
			u, err := url.Parse(svc.URL)
			if svc.Provider != "url" || err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(svc.URL, "?#") {
				return op, fmt.Errorf("%s: missing URL binding", n.ID)
			}
			op.Services[n.Service] = strings.TrimRight(svc.URL, "/")
			op.Calls = append(op.Calls, n)
		case "jq":
			if op.Query.ID != "" || n.OutputMode != "single" {
				return op, fmt.Errorf("%s: expected one single-result jq", n.ID)
			}
			q, err := gojq.Parse(n.JQ)
			if err != nil {
				return op, fmt.Errorf("%s: invalid jq", n.ID)
			}
			if _, err = gojq.Compile(q); err != nil {
				return op, fmt.Errorf("%s: cannot compile jq", n.ID)
			}
			op.Query = n
		case "response":
			if op.Response.ID != "" || n.Status < 200 || n.Status > 599 || n.Status == 204 || n.Status == 205 || n.Status == 304 || len(n.Inputs) != 1 || len(n.Headers) != 1 || n.Headers["Content-Type"] != "application/json" {
				return op, fmt.Errorf("%s: expected one JSON response", n.ID)
			}
			op.Response = n
		default:
			return op, fmt.Errorf("%s: unsupported node", n.ID)
		}
	}
	if len(op.Calls) < 1 || len(op.Calls) > 10 || op.Query.ID == "" || op.Response.Inputs["body"] != op.Query.ID {
		return op, fmt.Errorf("expected 1-10 parallel calls, jq and direct response")
	}
	used := map[string]bool{}
	for _, ref := range op.Query.Inputs {
		used[ref] = true
	}
	for _, n := range op.Calls {
		if !used[n.ID+".body"] {
			return op, fmt.Errorf("%s: unused call", n.ID)
		}
		delete(used, n.ID+".body")
	}
	if len(used) != 0 {
		return op, fmt.Errorf("%s: only call bodies supported", op.Query.ID)
	}
	return op, nil
}
