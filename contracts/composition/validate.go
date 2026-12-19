package composition

import (
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

var identifier = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]*$")
var placeholder = regexp.MustCompile("\\{([A-Za-z][A-Za-z0-9_]*)\\}")

func parameters(path string) (map[string]bool, bool) {
	params := map[string]bool{}
	for _, m := range placeholder.FindAllStringSubmatch(path, -1) {
		params[m[1]] = true
	}
	return params, strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") && !strings.ContainsAny(placeholder.ReplaceAllString(path, ""), "{}?# \r\n")
}

// Validate checks a parsed pair. The caller must explicitly authorize each
// referenced binding. No network requests are made.
func Validate(flow *Document[Flow], env *Document[Environment], allow func(service, destination string) bool) error {
	return new(plan).validate(flow, env, allow)
}

// ValidateWithWarnings also reports nodes excluded from execution.
func ValidateWithWarnings(flow *Document[Flow], env *Document[Environment], allow func(string, string) bool) ([]Diagnostic, error) {
	var p plan
	err := p.validate(flow, env, allow)
	return p.unused, err
}

type plan struct {
	consumers                    map[string]int
	flow                         Flow
	cache                        CacheConfig
	environment, workspace, name string
	services                     map[string]Service
	order                        []Node
	unused                       []Diagnostic
}

// validator holds source locations and indexes needed only during validation.
type validator struct {
	flow                   *Document[Flow]
	env                    *Document[Environment]
	allow                  func(string, string) bool
	src                    *yaml.Node
	params                 map[string]bool
	ids                    map[string]int
	requestIndex, response int
}

func (p *plan) validate(flow *Document[Flow], env *Document[Environment], allow func(string, string) bool) error {
	p.flow, p.services = flow.Spec, maps.Clone(env.Spec.Services)
	v := validator{
		flow: flow, env: env, allow: allow, src: lookup(flow.Source.Content[0], "spec"),
		ids: map[string]int{}, requestIndex: -1, response: -1,
	}
	if err := v.validateFlow(p); err != nil {
		return err
	}
	if err := v.validateNodes(); err != nil {
		return err
	}
	return v.validateGraph(p)
}

func (v *validator) validateFlow(p *plan) error {
	flow, env, src := v.flow, v.env, v.src
	spec := flow.Spec
	if len(spec.Nodes) > 50 || !limit(src, "timeoutMs", spec.TimeoutMS, 10000) || !limit(src, "maxCalls", spec.MaxCalls, 30) || !limit(src, "maxConcurrent", spec.MaxConcurrent, 10) {
		return problem(flow.File, src, "", "spec", "invalid flow limits")
	}
	p.cache, p.environment, p.workspace, p.name = env.Spec.Cache, env.Metadata.Name, env.Spec.Workspace, flow.Metadata.Name
	if h := lookup(src, "onError"); h != src || spec.OnError.JQ != "" {
		if _, err := compile(spec.OnError.JQ); err != nil {
			return problem(flow.File, h, "", "onError.jq", err.Error())
		}
	}
	proxy := spec.Mode == "proxy"
	if proxy {
		if err := v.bind(spec.Upstream, "", "upstream", lookup(src, "upstream")); err != nil {
			return err
		}
	} else if spec.Mode != "aggregate" || lookup(src, "upstream") != src {
		return problem(flow.File, lookup(src, "mode"), "", "mode", "unsupported mode")
	}
	params, ok := parameters(spec.Endpoint.Path)
	if spec.Endpoint.Method != "GET" && !(proxy && httpMethod(spec.Endpoint.Method)) {
		return problem(flow.File, lookup(src, "endpoint", "method"), "", "endpoint.method", "only GET supported for aggregate endpoints")
	}
	if !ok {
		return problem(flow.File, lookup(src, "endpoint"), "", "endpoint", "invalid path")
	}
	v.params = params
	return nil
}

func (v *validator) bind(service, id, field string, source *yaml.Node) error {
	flow, env, allow := v.flow, v.env, v.allow
	s, exists := env.Spec.Services[service]
	if !exists || service == "" {
		return problem(flow.File, source, id, field, "missing environment binding "+service)
	}
	binding := lookup(env.Source.Content[0], "spec", "services", service)
	if s.Provider != "url" {
		return problem(env.File, lookup(binding, "provider"), id, "services."+service+".provider", "unsupported provider")
	}
	u, err := url.Parse(s.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(s.URL, "?#") || allow == nil || !allow(service, s.URL) {
		return problem(env.File, lookup(binding, "url"), id, "services."+service+".url", "invalid or unauthorized destination")
	}
	return nil
}

func ValidateSuite(s *Document[Suite], flow *Document[Flow], env *Document[Environment]) error {
	if s.Spec.Composition != flow.Metadata.Name || s.Spec.Environment != env.Metadata.Name {
		return problem(s.File, lookup(s.Source.Content[0], "spec"), "", "spec", "suite target mismatch")
	}
	calls := map[string]bool{}
	for _, n := range flow.Spec.Nodes {
		if n.Type == "call" || n.Type == "forEach" && n.Service != "" {
			calls[n.ID] = true
		}
	}
	if flow.Spec.Mode == "proxy" {
		calls["service_response"] = true
	}
	cases := lookup(s.Source.Content[0], "spec", "cases")
	if len(s.Spec.Cases) == 0 {
		return problem(s.File, cases, "", "cases", "missing cases")
	}
	for i, c := range s.Spec.Cases {
		raw := cases
		if i < len(cases.Content) {
			raw = cases.Content[i]
		}
		for _, id := range slices.Sorted(maps.Keys(c.Mocks)) {
			for _, reply := range c.Mocks[id] {
				if reply.DelayMS < 0 || reply.Status < 100 || reply.Status > 599 {
					return problem(s.File, lookup(raw, "mocks", id), id, "mocks", "invalid mock response")
				}
			}
			if !calls[id] || len(c.Mocks[id]) == 0 {
				return problem(s.File, lookup(raw, "mocks", id), id, "mocks", "unknown call or empty mock sequence")
			}
		}
		for _, id := range slices.Sorted(maps.Keys(c.Expect.Calls)) {
			if !calls[id] {
				return problem(s.File, lookup(raw, "expect", "calls", id), id, "expect.calls", "unknown call")
			}
		}
		if c.Name == "" || c.Request.Method != flow.Spec.Endpoint.Method {
			return problem(s.File, raw, "", fmt.Sprintf("cases[%d]", i), "invalid case name or method")
		}
	}
	return nil
}

func httpMethod(m string) bool {
	return slices.Contains([]string{"GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE"}, m)
}

func limit(raw *yaml.Node, key string, value, max int) bool {
	return value == 0 && lookup(raw, key) == raw || value > 0 && value <= max
}
