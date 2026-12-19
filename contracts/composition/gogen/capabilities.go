package gogen

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/boxer/contracts/composition"
	"github.com/boxer/contracts/composition/gogen/internal/typed"
)

// Check cache policy before validating both source forms, then check
// constraints shared by the templates and the full runtime.
func validateTarget(f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) (operation, error) {
	var empty operation
	var cache composition.CacheConfig
	for _, n := range f.Spec.Nodes {
		if n.Type == "cache" {
			cache = e.Spec.Cache
			if (cache.Backend != "" && cache.Backend != "local") || cache.Address != "" || cache.SharedGroup != "" {
				return empty, fmt.Errorf("%s: unsupported cache configuration (only local without address or sharedGroup)", n.ID)
			}
		}
	}
	env := *e
	if env.Source == nil || len(env.Source.Content) == 0 {
		env.Source = typed.Source(env.Spec)
	}
	services := map[string]string{}
	allow := func(name, dest string) bool {
		base, err := binding(e.Spec, name)
		if err != nil || dest != e.Spec.Services[name].URL {
			return false
		}
		services[name] = base
		return true
	}
	if f.Source != nil {
		if len(f.Source.Content) == 0 {
			return empty, fmt.Errorf("missing flow source root")
		}
		if err := composition.Validate(f, &env, allow); err != nil {
			return empty, err
		}
	}
	flow := *f
	flow.Source = typed.Source(flow.Spec)
	if err := composition.Validate(&flow, &env, allow); err != nil {
		return empty, err
	}
	spec := flow.Spec
	if _, err := parameters(spec.Endpoint.Path); err != nil {
		return empty, err
	}
	for _, n := range spec.Nodes {
		switch n.Type {
		case "cache", "log", "static", "set", "call", "jq", "response", "service_request", "validation", "merge", "parallel", "allSettled", "forEach", "branch", "switch":
		default:
			return empty, fmt.Errorf("%s: unsupported node %s", n.ID, n.Type)
		}
		if n.Path != "" {
			if _, err := parameters(n.Path); err != nil {
				return empty, fmt.Errorf("%s: %w", n.ID, err)
			}
		}
		if n.Type == "response" && n.Status != 0 && !jsonStatus(n.Status) {
			return empty, fmt.Errorf("%s: unsupported JSON status", n.ID)
		}
		seen := map[string]bool{}
		for k, v := range n.Headers {
			key := http.CanonicalHeaderKey(k)
			if seen[key] || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
				return empty, fmt.Errorf("%s: invalid header", n.ID)
			}
			seen[key] = true
			switch key {
			case "Content-Type":
				if v != "application/json" {
					return empty, fmt.Errorf("%s: unsupported content type", n.ID)
				}
			case "Accept", "Accept-Language", "Content-Language", "Cache-Control", "X-Request-Id", "X-Trace-Id", "Retry-After":
			default:
				return empty, fmt.Errorf("%s: unsupported header %q", n.ID, k)
			}
		}
	}
	return operation{Route: spec.Endpoint.Path, Upstream: spec.Upstream, Services: services,
		FlowName: flow.Metadata.Name, Environment: env.Metadata.Name, Workspace: env.Spec.Workspace, Cache: cache}, nil
}

var segment = regexp.MustCompile(`^([A-Za-z0-9_~-][A-Za-z0-9_.~-]*|\{[A-Za-z][A-Za-z0-9_]*\})$`)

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

func jsonStatus(status int) bool {
	return status >= 200 && status <= 599 && status != 204 && status != 205 && status != 304
}
