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

func (p *plan) validate(flow *Document[Flow], env *Document[Environment], allow func(string, string) bool) error {
	p.flow, p.services = flow.Spec, maps.Clone(env.Spec.Services)
	spec := flow.Spec
	src := lookup(flow.Source.Content[0], "spec")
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
	requestIndex := -1
	bind := func(service, id, field string, source *yaml.Node) error {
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
	if proxy {
		if err := bind(spec.Upstream, "", "upstream", lookup(src, "upstream")); err != nil {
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
		case "service_request":
			if n.Type != "service_request" {
				return fail(i, "id", "reserved name")
			}
		case "request", "service_response", "response":
			return fail(i, "id", "reserved name")
		}
		if !identifier.MatchString(n.ID) {
			return fail(i, "id", "invalid name")
		}
		if _, exists := ids[n.ID]; exists {
			return fail(i, "id", "duplicate node")
		}
		ids[n.ID] = i
		raw := nodeSource(i)
		has := func(key string) bool { return lookup(raw, key) != raw }
		var fields []string
		switch n.Type {
		case "log":
			fields = []string{"requiredEffect"}
			for key := range n.Inputs {
				if !identifier.MatchString(key) {
					return fail(i, "inputs", "expected field names")
				}
			}
		case "cache":
			fields = []string{"operation", "onError", "requiredEffect"}
			if !p.cache.valid(allow) {
				return fail(i, "operation", "invalid or unauthorized environment cache")
			}
			if n.Inputs["key"] == "" {
				return fail(i, "inputs.key", "missing cache key")
			}
			count := 1
			switch n.Operation {
			case "get":
				if !slices.Contains([]string{"", "miss", "fail"}, n.OnError) {
					return fail(i, "onError", "expected miss or fail")
				}
			case "set":
				fields = append(fields, "ttlMs")
				count = 2
				if n.Inputs["value"] == "" || !limit(raw, "ttlMs", n.TTLMS, 86400000) {
					return fail(i, "inputs", "expected value and valid TTL")
				}
				fallthrough
			case "delete":
				if n.OnError != "fail" && n.OnError != "ignore" {
					return fail(i, "onError", "expected fail or ignore")
				}
			default:
				return fail(i, "operation", "expected get, set or delete")
			}
			if len(n.Inputs) != count {
				return fail(i, "inputs", "unexpected cache input")
			}
		case "static":
			fields = []string{"value"}
			if !has("value") || len(n.Inputs) != 0 {
				return fail(i, "value", "expected literal without inputs")
			}
		case "set":
			if len(n.Inputs) != 1 || n.Inputs["value"] == "" {
				return fail(i, "inputs.value", "expected value")
			}
		case "validation":
			fields = []string{"schema"}
			if len(n.Inputs) != 1 || n.Inputs["value"] == "" || !n.Schema.valid() {
				return fail(i, "schema", "expected value and supported schema")
			}
		case "merge", "parallel", "allSettled":
			fields = []string{"branches"}
			if n.Type == "parallel" && n.Mode != "allSettled" {
				fields = append(fields, "failFast")
			}
			if n.Type != "allSettled" {
				fields = append(fields, "mode")
			}
			if n.Type == "merge" && n.Mode == "named" {
				if len(n.Inputs) == 0 || has("branches") {
					return fail(i, "inputs", "expected named inputs")
				}
				break
			}
			if len(n.Branches) == 0 || len(n.Inputs) > 0 {
				return fail(i, "branches", "expected ordered references")
			}
			if n.Type == "parallel" && !slices.Contains([]string{"", "all", "allSettled"}, n.Mode) {
				return fail(i, "mode", "unsupported parallel mode")
			}
			if n.Type == "merge" {
				if !slices.Contains([]string{"object", "array", "byKey"}, n.Mode) {
					return fail(i, "mode", "unsupported merge mode")
				}
				if n.Mode == "byKey" {
					fields = append(fields, "key")
					if n.Key == "" {
						return fail(i, "key", "missing merge key")
					}
				}
			}
		case "branch", "switch":
			fields = []string{"jq", "else"}
			if n.Type == "branch" {
				fields = append(fields, "then")
			} else {
				fields = append(fields, "cases")
			}
			if n.Else == "" || n.Type == "branch" && n.Then == "" || n.Type == "switch" && len(n.Cases) == 0 {
				return fail(i, "else", "missing branch target")
			}
			if _, err := compile(n.JQ); err != nil {
				return fail(i, "jq", err.Error())
			}
		case "forEach":
			fields = []string{"maxItems", "concurrency", "onError"}
			if !limit(raw, "maxItems", n.MaxItems, 20) || !limit(raw, "concurrency", n.Concurrency, 10) || len(n.Inputs) != 1 || n.Inputs["items"] == "" {
				return fail(i, "inputs", "expected items and valid forEach limits")
			}
			if !slices.Contains([]string{"", "fail", "skip", "default", "settled"}, n.OnError) {
				return fail(i, "onError", "unsupported item strategy")
			}
			if n.OnError == "default" {
				fields = append(fields, "default")
				if !has("default") {
					return fail(i, "default", "missing default")
				}
			}
			if has("jq") {
				fields = append(fields, "jq")
				if _, err := compile(n.JQ); err != nil {
					return fail(i, "jq", err.Error())
				}
				break
			}
			fallthrough
		case "call":
			fields = append(fields, "service", "method", "path", "timeoutMs", "retry", "successStatuses", "headers")
			if n.Type == "call" {
				fields = append(fields, "requiredEffect", "onError")
				switch n.OnError {
				case "", "fail":
				case "skip":
					if n.RequiredEffect {
						return fail(i, "onError", "required call cannot skip")
					}
				case "default":
					fields = append(fields, "default")
					if !has("default") {
						return fail(i, "default", "missing default")
					}
				case "branch":
					fields = append(fields, "fallback")
					if n.Fallback == "" {
						return fail(i, "fallback", "missing fallback")
					}
				default:
					return fail(i, "onError", "unsupported error strategy")
				}
			}
			if !httpMethod(n.Method) {
				return fail(i, "method", "unsupported method")
			}
			if !limit(raw, "timeoutMs", n.TimeoutMS, 3000) {
				return fail(i, "timeoutMs", "invalid timeout")
			}
			for _, status := range n.SuccessStatuses {
				if status < 100 || status > 599 {
					return fail(i, "successStatuses", "invalid HTTP status")
				}
			}
			r := n.Retry
			if (has("retry") || r != (Retry{})) && (r.MaxAttempts < 1 || r.MaxAttempts > 3 || r.BackoffMS < 0 || r.BackoffMS > 10000 || r.MaxAttempts > 1 && !r.Safe && !slices.Contains([]string{"GET", "HEAD", "OPTIONS"}, n.Method)) {
				return fail(i, "retry", "unsafe or invalid retry")
			}
			keys, ok := parameters(n.Path)
			if !ok {
				return fail(i, "path", "invalid path")
			}
			if n.Type == "forEach" {
				if len(keys) != 1 || !keys["item"] {
					return fail(i, "path", "expected {item}")
				}
			} else {
				for _, k := range slices.Sorted(maps.Keys(keys)) {
					if _, ok := n.Inputs[k]; !ok {
						return fail(i, "inputs."+k, "missing path input")
					}
				}
				for k := range n.Inputs {
					if !keys[k] && k != "body" {
						return fail(i, "inputs", "unexpected path input")
					}
				}
			}
			if err := bind(n.Service, n.ID, "service", lookup(raw, "service")); err != nil {
				return err
			}
		case "service_request":
			if !proxy || requestIndex >= 0 || len(n.Inputs) != 1 || n.Inputs["body"] == "" {
				return fail(i, "inputs", "expected one proxy service_request with body")
			}
			requestIndex = i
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
			if !(proxy && n.Status == 0) && (n.Status < 100 || n.Status > 599) {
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
	consumers := make(map[string]int)
	state := make([]int, len(nodes))
	var visit func(int) error
	visit = func(i int) error {
		state[i] = 1
		edge := func(field, ref string, control bool) error {
			id, part, has := strings.Cut(ref, ".")
			if !control && ref == "request.body" {
				return nil
			}
			if proxy && !control && ref == "service_response.body" {
				if requestIndex < 0 {
					return nil
				}
				id = nodes[requestIndex].ID
				has = false
			} else if j, ok := ids[id]; ok && nodes[j].Type == "service_request" {
				return fail(i, field, "invalid service_request reference")
			}
			if id == "request" && !control && strings.HasPrefix(part, "path.") && params[strings.TrimPrefix(part, "path.")] {
				return nil
			}
			consumers[id]++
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
			callField := nodes[j].Type == "call" && slices.Contains([]string{"body", "status", "headers", "durationMs", "error", "skipped"}, part)
			cacheField := nodes[j].Type == "cache" && slices.Contains([]string{"hit", "value", "error"}, part)
			if nodes[j].Type == "response" || has && (control || !callField && !cacheField) {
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
		n := nodes[i]
		for _, ref := range n.Branches {
			if err := edge("branches", ref, false); err != nil {
				return err
			}
		}
		for _, key := range slices.Sorted(maps.Keys(n.Cases)) {
			if err := edge("cases."+key, n.Cases[key], false); err != nil {
				return err
			}
		}
		for _, target := range []struct{ field, ref string }{{"then", n.Then}, {"else", n.Else}, {"fallback", n.Fallback}} {
			if target.ref != "" {
				if err := edge(target.field, target.ref, false); err != nil {
					return err
				}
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
	if requestIndex >= 0 && state[requestIndex] == 0 {
		if err := visit(requestIndex); err != nil {
			return err
		}
	}
	if err := visit(response); err != nil {
		return err
	}
	p.consumers = maps.Clone(consumers)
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
