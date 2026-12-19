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
	order  []Node
	unused []Diagnostic
}

func (p *plan) validate(flow *Document[Flow], env *Document[Environment], allow func(string, string) bool) error {
	spec := flow.Spec
	src := lookup(flow.Source.Content[0], "spec")
	if spec.Mode != "aggregate" {
		return problem(flow.File, lookup(src, "mode"), "", "mode", "unsupported mode")
	}
	params, ok := parameters(spec.Endpoint.Path)
	if spec.Endpoint.Method != "GET" {
		return problem(flow.File, lookup(src, "endpoint", "method"), "", "endpoint.method", "only GET supported")
	}
	if !ok {
		return problem(flow.File, lookup(src, "endpoint"), "", "endpoint", "invalid path")
	}
	nodes := spec.Nodes
	ids := map[string]int{}
	response := -1
	nodeSource := func(i int) *yaml.Node {
		raw := lookup(src, "nodes")
		if i >= len(raw.Content) {
			return &yaml.Node{Line: raw.Line, Column: raw.Column}
		}
		return raw.Content[i]
	}
	fail := func(i int, field, reason string) *Diagnostic {
		n := lookup(nodeSource(i), strings.Split(field, ".")...)
		return &Diagnostic{File: flow.File, Node: nodes[i].ID, Field: field, Reason: reason, Target: "go", Line: n.Line, Column: n.Column}
	}
	for i, n := range nodes {
		switch n.ID {
		case "request", "service_request", "service_response", "response":
			return fail(i, "id", "reserved name")
		}
		if !identifier.MatchString(n.ID) {
			return fail(i, "id", "invalid name")
		}
		if _, exists := ids[n.ID]; exists {
			return fail(i, "id", "duplicate node")
		}
		ids[n.ID] = i
		var fields []string
		switch n.Type {
		case "call":
			fields = []string{"service", "method", "path", "requiredEffect"}
			if n.Method != "GET" {
				return fail(i, "method", "only GET supported")
			}
			keys, ok := parameters(n.Path)
			if !ok {
				return fail(i, "path", "invalid path")
			}
			for _, k := range slices.Sorted(maps.Keys(keys)) {
				if _, ok := n.Inputs[k]; !ok {
					return fail(i, "inputs."+k, "missing path input")
				}
			}
			if len(n.Inputs) != len(keys) {
				return fail(i, "inputs", "unexpected path input")
			}
			s, exists := env.Spec.Services[n.Service]
			if !exists || n.Service == "" {
				return fail(i, "service", "missing environment binding "+n.Service)
			}
			binding := lookup(env.Source.Content[0], "spec", "services", n.Service)
			if s.Provider != "url" {
				return problem(env.File, lookup(binding, "provider"), n.ID, "services."+n.Service+".provider", "unsupported provider")
			}
			u, err := url.Parse(s.URL)
			if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") || strings.ContainsAny(s.URL, "?#") || allow == nil || !allow(n.Service, s.URL) {
				return problem(env.File, lookup(binding, "url"), n.ID, "services."+n.Service+".url", "invalid or unauthorized destination")
			}
		case "jq":
			fields = []string{"jq", "outputMode"}
			switch n.OutputMode {
			case "first", "single", "array":
			default:
				return fail(i, "outputMode", "unsupported jq mode")
			}
			if _, err := compile(n.JQ); err != nil {
				return fail(i, "jq", err.Error())
			}
		case "response":
			fields = []string{"status", "headers"}
			if response >= 0 {
				return fail(i, "type", "duplicate response")
			}
			response = i
			if n.Status < 100 || n.Status > 599 {
				return fail(i, "status", "invalid HTTP status")
			}
			if _, ok := n.Inputs["body"]; !ok {
				return fail(i, "inputs.body", "missing response body")
			}
			if len(n.Inputs) != 1 {
				return fail(i, "inputs", "unexpected response input")
			}
		default:
			return fail(i, "type", "unsupported node")
		}
		raw := nodeSource(i)
		for j := 0; j < len(raw.Content); j += 2 {
			key := raw.Content[j].Value
			if !slices.Contains([]string{"id", "type", "inputs", "after"}, key) && !slices.Contains(fields, key) {
				return fail(i, key, "field unsupported for "+n.Type)
			}
		}
	}
	if response < 0 {
		return problem(flow.File, src, "", "nodes", "missing response")
	}
	state := make([]int, len(nodes))
	var visit func(int) error
	visit = func(i int) error {
		state[i] = 1
		edge := func(field, ref string, control bool) error {
			id, part, has := strings.Cut(ref, ".")
			if id == "request" && !control && strings.HasPrefix(part, "path.") && params[strings.TrimPrefix(part, "path.")] {
				return nil
			}
			j, exists := ids[id]
			if !exists {
				return fail(i, field, "unknown reference "+ref)
			}
			if state[j] == 1 {
				return fail(i, field, "dependency cycle via "+id)
			}
			if state[j] == 0 {
				if err := visit(j); err != nil {
					return err
				}
			}
			if nodes[j].Type == "response" || (control && has) || (!control && has && !(nodes[j].Type == "call" && (part == "body" || part == "status" || part == "headers"))) {
				return fail(i, field, "invalid reference "+ref)
			}
			return nil
		}
		for _, key := range slices.Sorted(maps.Keys(nodes[i].Inputs)) {
			ref := nodes[i].Inputs[key]
			if err := edge("inputs."+key, ref, false); err != nil {
				return err
			}
		}
		for _, ref := range nodes[i].After {
			if err := edge("after", ref, true); err != nil {
				return err
			}
		}
		p.order = append(p.order, nodes[i])
		state[i] = 2
		return nil
	}
	// Only response and required effects (including their dependencies) run.
	for i, n := range nodes {
		if n.RequiredEffect && state[i] == 0 {
			if err := visit(i); err != nil {
				return err
			}
		}
	}
	if err := visit(response); err != nil {
		return err
	}
	active := len(p.order)
	// Still reject broken references and cycles in disconnected subgraphs.
	for i := range nodes {
		if state[i] == 0 {
			if err := visit(i); err != nil {
				return err
			}
		}
	}
	for _, n := range p.order[active:] {
		p.unused = append(p.unused, *fail(ids[n.ID], "id", "unused node"))
	}
	p.order = p.order[:active]
	return nil
}

func ValidateSuite(s *Document[Suite], flow *Document[Flow], env *Document[Environment]) error {
	if s.Spec.Composition != flow.Metadata.Name || s.Spec.Environment != env.Metadata.Name {
		return problem(s.File, lookup(s.Source.Content[0], "spec"), "", "spec", "suite target mismatch")
	}
	calls := map[string]bool{}
	for _, n := range flow.Spec.Nodes {
		if n.Type == "call" {
			calls[n.ID] = true
		}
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
