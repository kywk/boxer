// Package konggen emits DB-less Kong configuration for validated flows.
package konggen

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/boxer/contracts/composition"
	"gopkg.in/yaml.v3"
)

var parameter = regexp.MustCompile(`\{[A-Za-z][A-Za-z0-9_]*\}`)

func routePath(path string) string {
	result := "~"
	start := 0
	for _, span := range parameter.FindAllStringIndex(path, -1) {
		result += regexp.QuoteMeta(path[start:span[0]]) + "[^/]+"
		start = span[1]
	}
	return result + regexp.QuoteMeta(path[start:]) + "$"
}

type flow = composition.Document[composition.Flow]
type environment = composition.Document[composition.Environment]

func Write(dir string, f *flow, e *environment) error { return WriteProject(dir, []*flow{f}, e) }

type service struct {
	Name    string
	URL     string
	Retries int
	Routes  []any
}

// WriteProject emits service-less aggregate routes and groups proxy routes
// under their physical Kong Service. Dependencies include both kinds of URL.
func WriteProject(dir string, flows []*flow, e *environment) error {
	if len(flows) == 0 || e == nil {
		return fmt.Errorf("flows and environment required")
	}
	var routes []any
	var services []*service
	bindings := map[string]*service{}
	deps := map[string]string{}
	names := map[string]string{}
	paths := map[string]string{}
	for _, f := range flows {
		if f == nil || f.Source == nil {
			return fmt.Errorf("expected parsed flow")
		}
		if err := composition.Validate(f, e, func(name, url string) bool { return e.Spec.Services[name].URL == url }); err != nil {
			return err
		}
		name := f.Metadata.Name
		endpoint := f.Spec.Endpoint
		path := routePath(endpoint.Path)
		key := endpoint.Method + " " + path
		if prev, ok := names[name]; ok {
			return fmt.Errorf("name conflict: %s and %s", prev, f.File)
		}
		if prev, ok := paths[key]; ok {
			return fmt.Errorf("route conflict: %s and %s", prev, f.File)
		}
		names[name], paths[key] = f.File, f.File
		config, err := configuration(f, e, deps)
		if err != nil {
			if _, ok := err.(*composition.Diagnostic); ok {
				return err
			}
			return fmt.Errorf("%s: %w", f.File, err)
		}
		route := map[string]any{
			"name": name, "methods": []string{endpoint.Method}, "paths": []string{path}, "strip_path": false,
			"plugins": []any{map[string]any{"name": "boxer", "config": config}},
		}
		if f.Spec.Mode == "aggregate" {
			routes = append(routes, route)
			continue
		}
		upstream := f.Spec.Upstream
		if bindings[upstream] == nil {
			s := &service{Name: upstream, URL: deps[upstream]}
			services = append(services, s)
			bindings[upstream] = s
		}
		s := bindings[upstream]
		s.Routes = append(s.Routes, route)
	}
	doc := map[string]any{"_format_version": "3.0"}
	if len(routes) > 0 {
		doc["routes"] = routes
	}
	if len(services) > 0 {
		doc["services"] = services
	}
	if err := writeYAML(dir, "kong.yaml", doc); err != nil {
		return err
	}
	return writeYAML(dir, "dependencies.yaml", map[string]any{"plugins": []string{"boxer"}, "services": deps})
}

func field(n *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i+1]
		}
	}
	return n
}

func unsupported(f *flow, at *yaml.Node, id, name, reason string) error {
	return &composition.Diagnostic{File: f.File, Line: at.Line, Column: at.Column,
		Target: "kong", Node: id, Field: name, Reason: reason}
}

func configuration(f *flow, e *environment, deps map[string]string) (map[string]any, error) {
	// Preserve omitted status and the original YAML field spelling.
	var source struct {
		Spec struct{ Nodes []map[string]any }
	}
	if err := f.Source.Decode(&source); err != nil {
		return nil, err
	}
	spec := f.Spec
	src := field(f.Source.Content[0], "spec")
	if spec.OnError.JQ != "" {
		return nil, unsupported(f, field(field(src, "onError"), "jq"), "", "spec.onError.jq",
			"unsupported flow error handler, use a target that supports recovery")
	}
	// Gateway compares every route against the same project allowlist.
	services := deps
	config := map[string]any{"mode": spec.Mode, "path": spec.Endpoint.Path, "nodes": source.Spec.Nodes, "services": services}
	for k, v := range map[string]int{"timeoutMs": spec.TimeoutMS, "maxCalls": spec.MaxCalls, "maxConcurrent": spec.MaxConcurrent} {
		if v != 0 {
			config[k] = v
		}
	}
	if spec.Mode == "proxy" {
		switch spec.Endpoint.Method {
		case "POST", "GET", "PUT", "PATCH", "DELETE":
		default:
			return nil, fmt.Errorf("unsupported proxy method")
		}
		config["upstream"] = spec.Upstream
		config["method"] = spec.Endpoint.Method
		services[spec.Upstream] = e.Spec.Services[spec.Upstream].URL
	}
	for i, n := range spec.Nodes {
		switch n.Type {
		case "call":
			if n.Method != "GET" || len(n.Headers) > 0 {
				return nil, fmt.Errorf("node %s: unsupported call method or headers", n.ID)
			}
			// Lua binds inputs only to complete path segments.
			parts := strings.Split(n.Path, "/")
			for key := range n.Inputs {
				if !slices.Contains(parts, "{"+key+"}") {
					node := field(src, "nodes").Content[i]
					return nil, unsupported(f, field(field(node, "inputs"), key), n.ID, "inputs."+key,
						"expected a full path parameter, check the call path and request body")
				}
			}
			services[n.Service] = e.Spec.Services[n.Service].URL
		case "jq":
			if len(n.JQ) > 4096 {
				return nil, fmt.Errorf("node %s: unsupported jq mode or size", n.ID)
			}
		case "service_request":
		case "response":
			if n.Status != 0 && n.Status < 200 || len(n.Headers) > 0 && (len(n.Headers) != 1 || n.Headers["Content-Type"] != "application/json") {
				return nil, fmt.Errorf("node %s: unsupported response", n.ID)
			}
		default:
			return nil, fmt.Errorf("node %s: unsupported type %s", n.ID, n.Type)
		}
		for field := range source.Spec.Nodes[i] {
			switch field {
			case "id", "type", "service", "method", "path", "inputs", "jq", "outputMode", "status", "headers", "after", "timeoutMs", "retry":
			default:
				return nil, fmt.Errorf("node %s: unsupported field %s", n.ID, field)
			}
		}
	}

	return config, nil
}

func writeYAML(dir, name string, v any) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}
