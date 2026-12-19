// Package gogen emits a standalone Go server for aggregate and proxy flows.
package gogen

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"net/http"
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
	Module, Flow                     string
	FlowName, Environment, Workspace string
	Cache                            composition.CacheConfig
	Name, Method, Route, Upstream    string
	Request                          composition.Node
	Calls                            []composition.Node
	Services                         map[string]string
	Query, Response                  composition.Node
}

// Write writes into an existing empty staging directory. The caller authorizes
// service destinations before generation and publishes only on success.
func Write(dir, module string, f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) error {
	// Legacy callers may construct a single flow without YAML metadata.
	if f != nil && f.Metadata.Name == "" {
		copyFlow := *f
		copyFlow.Metadata.Name = "operation"
		f = &copyFlow
	}
	return WriteProject(dir, module, []*composition.Document[composition.Flow]{f}, e)
}

type project struct {
	Module                             string
	Operations                         []operation
	HasProxy, HasAggregate, HasRuntime bool
}

// WriteProject validates all operations before writing the standalone module.
// As with Write, the caller authorizes bindings and publishes the staging dir.
func WriteProject(dir, module string, flows []*composition.Document[composition.Flow], e *composition.Document[composition.Environment]) error {
	if !modulePath.MatchString(module) || strings.Contains(module, "..") || strings.Contains(module+"/", "./") {
		return fmt.Errorf("invalid module path")
	}
	if len(flows) == 0 || e == nil {
		return fmt.Errorf("flows and environment required")
	}
	proj := project{Module: module}
	mux := http.NewServeMux()
	names := map[string]string{"router": "NewRouter"}
	origins := map[string]string{}
	for i, f := range flows {
		if f == nil {
			return fmt.Errorf("flow %d is nil", i)
		}
		source := fmt.Sprintf("%s (%s, flow %d)", f.File, f.Metadata.Name, i)
		op, err := validatedPlan(f, e)
		op.Module = module
		if err != nil {
			return fmt.Errorf("%s: %w", source, err)
		}
		op.Method = f.Spec.Endpoint.Method
		pattern := op.Method + " " + op.Route
		if err := register(mux, pattern); err != nil {
			return fmt.Errorf("%s: route conflict: %w (sources %v)", source, err, origins)
		}
		origins[pattern] = source
		for _, part := range words.FindAllString(f.Metadata.Name, -1) {
			op.Name += strings.ToUpper(part[:1]) + part[1:]
		}
		if op.Name == "" {
			return fmt.Errorf("%s: invalid operation name", source)
		}
		key := strings.ToLower(op.Name)
		if prev, ok := names[key]; ok {
			return fmt.Errorf("%s: handler name conflict with %s", source, prev)
		}
		names[key] = source
		proj.Operations = append(proj.Operations, op)
		if op.Flow != "" {
			proj.HasRuntime = true
		} else if op.Upstream != "" {
			proj.HasProxy = true
		} else {
			proj.HasAggregate = true
		}
	}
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
	write := func(name, source string, value any) error {
		var buf bytes.Buffer
		if err := tmpl.ExecuteTemplate(&buf, source+".tmpl", value); err != nil {
			return err
		}
		data := buf.Bytes()
		if strings.HasSuffix(name, ".go") {
			formatted, err := format.Source(data)
			if err != nil {
				return fmt.Errorf("format %s: %w", name, err)
			}
			data = formatted
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			return err
		}
		return nil
	}
	for _, name := range []string{"go.mod", "go.sum", "handler.go", "cmd/server/main.go"} {
		if err := write(name, filepath.Base(name), proj); err != nil {
			return err
		}
	}
	if proj.HasRuntime {
		if err := writeRuntime(dir); err != nil {
			return err
		}
		if err := write("runtime.go", "runtime.go", proj); err != nil {
			return err
		}
	}
	for _, op := range proj.Operations {
		source := "operation.go"
		if op.Flow != "" {
			source = "flow.go"
		}
		if err := write("flow_"+strings.ToLower(op.Name)+"_handler.go", source, op); err != nil {
			return err
		}
	}
	return nil
}

var words = regexp.MustCompile("[A-Za-z0-9]+")

// ServeMux reports ambiguous patterns (including renamed wildcards) by panic.
func register(mux *http.ServeMux, pattern string) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("%v", v)
		}
	}()
	mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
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
	if f.Mode == "proxy" {
		return planProxy(f, e)
	}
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
			base, err := binding(e, n.Service)
			if err != nil {
				return op, err
			}
			op.Services[n.Service] = base
			op.Calls = append(op.Calls, n)
		case "jq":
			if op.Query.ID != "" || n.OutputMode != "single" {
				return op, fmt.Errorf("%s: expected one single-result jq", n.ID)
			}
			if err := checkQuery(n); err != nil {
				return op, err
			}
			op.Query = n
		case "response":
			if op.Response.ID != "" || !jsonStatus(n.Status) || len(n.Inputs) != 1 || len(n.Headers) != 1 || n.Headers["Content-Type"] != "application/json" {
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

func binding(e composition.Environment, name string) (string, error) {
	svc := e.Services[name]
	u, err := url.Parse(svc.URL)
	if svc.Provider != "url" || err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(svc.URL, "?#") {
		return "", fmt.Errorf("%s: missing URL binding", name)
	}
	for _, part := range strings.Split(u.EscapedPath(), "/") {
		value, err := url.PathUnescape(part)
		if err != nil || value == "." || value == ".." || strings.ContainsAny(value, "/\\%") {
			return "", fmt.Errorf("%s: unsafe URL binding", name)
		}
	}
	return strings.TrimRight(svc.URL, "/"), nil
}

func checkQuery(n composition.Node) error {
	q, err := gojq.Parse(n.JQ)
	if err != nil {
		return fmt.Errorf("%s: invalid jq", n.ID)
	}
	if _, err = gojq.Compile(q); err != nil {
		return fmt.Errorf("%s: cannot compile jq", n.ID)
	}
	return nil
}

func jsonStatus(status int) bool {
	return status >= 200 && status <= 599 && status != 204 && status != 205 && status != 304
}

func planProxy(f composition.Flow, e composition.Environment) (op operation, err error) {
	op.Route = f.Endpoint.Path
	if _, err := parameters(op.Route); err != nil {
		return op, err
	}
	switch f.Endpoint.Method {
	case "GET", "POST", "PUT", "PATCH", "DELETE":
	default:
		return op, fmt.Errorf("unsupported proxy method")
	}
	base, err := binding(e, f.Upstream)
	if err != nil || f.Upstream == "" {
		return op, fmt.Errorf("missing URL binding for upstream %q", f.Upstream)
	}
	op.Upstream = f.Upstream
	op.Services = map[string]string{f.Upstream: base}
	ids := map[string]bool{}
	var send composition.Node
	for _, n := range f.Nodes {
		if n.ID == "" || ids[n.ID] || len(n.After) > 0 || n.RequiredEffect || len(n.Inputs) != 1 {
			return op, fmt.Errorf("%s: invalid proxy node or inputs", n.ID)
		}
		ids[n.ID] = true
		switch n.Type {
		case "jq":
			if n.OutputMode != "single" {
				return op, fmt.Errorf("%s: expected single jq", n.ID)
			}
			if err := checkQuery(n); err != nil {
				return op, err
			}
			for _, ref := range n.Inputs {
				switch {
				case ref == "request.body" && op.Request.ID == "":
					op.Request = n
				case ref == "service_response.body" && op.Query.ID == "":
					op.Query = n
				default:
					return op, fmt.Errorf("%s: unexpected proxy input %q", n.ID, ref)
				}
			}
		case "service_request":
			if send.ID != "" || n.Inputs["body"] == "" {
				return op, fmt.Errorf("%s: expected one service_request body", n.ID)
			}
			send = n
		case "response":
			validHeaders := len(n.Headers) == 0 || (len(n.Headers) == 1 && n.Headers["Content-Type"] == "application/json")
			if op.Response.ID != "" || n.Inputs["body"] == "" || (n.Status != 0 && !jsonStatus(n.Status)) || !validHeaders {
				return op, fmt.Errorf("%s: invalid proxy response", n.ID)
			}
			op.Response = n
		default:
			return op, fmt.Errorf("%s: unsupported proxy node", n.ID)
		}
	}
	if send.Inputs["body"] != op.Request.ID {
		return op, fmt.Errorf("expected service_request to reference request jq")
	}
	if op.Query.ID == "" || op.Response.Inputs["body"] != op.Query.ID {
		return op, fmt.Errorf("expected response to reference service_response jq")
	}
	return op, nil
}
