package composition

import (
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

func (v *validator) nodeSource(i int) *yaml.Node {
	raw := lookup(v.src, "nodes")
	if i >= len(raw.Content) {
		return &yaml.Node{Line: raw.Line, Column: raw.Column}
	}
	return raw.Content[i]
}

func (v *validator) fail(i int, field, reason string) *Diagnostic {
	n := lookup(v.nodeSource(i), strings.Split(field, ".")...)
	return &Diagnostic{File: v.flow.File, Node: v.flow.Spec.Nodes[i].ID, Field: field, Reason: reason, Target: "go", Line: n.Line, Column: n.Column}
}

func (v *validator) validateNodes() error {
	// Finish each node before checking the next ID to preserve the first error.
	for i, n := range v.flow.Spec.Nodes {
		if err := v.validateNode(i, n); err != nil {
			return err
		}
	}
	if v.response < 0 {
		return problem(v.flow.File, v.src, "", "nodes", "missing response")
	}
	return nil
}

func (v *validator) validateNode(i int, n Node) error {
	fail := v.fail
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
	if _, exists := v.ids[n.ID]; exists {
		return fail(i, "id", "duplicate node")
	}
	v.ids[n.ID] = i
	raw := v.nodeSource(i)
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
		if !v.env.Spec.Cache.valid(v.allow) {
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
		if err := v.bind(n.Service, n.ID, "service", lookup(raw, "service")); err != nil {
			return err
		}
	case "service_request":
		if v.flow.Spec.Mode != "proxy" || v.requestIndex >= 0 || len(n.Inputs) != 1 || n.Inputs["body"] == "" {
			return fail(i, "inputs", "expected one proxy service_request with body")
		}
		v.requestIndex = i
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
		if v.response >= 0 {
			return fail(i, "type", "duplicate response")
		}
		v.response = i
		if !(v.flow.Spec.Mode == "proxy" && n.Status == 0) && (n.Status < 100 || n.Status > 599) {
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
	return nil
}
