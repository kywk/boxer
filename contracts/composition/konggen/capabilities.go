package konggen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/boxer/contracts/composition"
	"gopkg.in/yaml.v3"
)

// Match graph.lua parameters: only whole segments count, scoped to one path.
func repeatedParameter(parts []string) bool {
	seen := map[string]bool{}
	for _, part := range parts {
		if part == "" || parameter.FindString(part) != part {
			continue
		}
		if seen[part] {
			return true
		}
		seen[part] = true
	}
	return false
}

// Check typed values and raw field presence before collecting dependencies.
func validateTarget(f *flow, raw []map[string]any) error {
	spec := f.Spec
	src := field(f.Source.Content[0], "spec")
	if spec.OnError.JQ != "" {
		return unsupported(f, field(field(src, "onError"), "jq"), "", "spec.onError.jq",
			"unsupported flow error handler, use a target that supports recovery")
	}
	if spec.Mode == "proxy" {
		switch spec.Endpoint.Method {
		case "POST", "GET", "PUT", "PATCH", "DELETE":
		default:
			return fmt.Errorf("unsupported proxy method")
		}
	}
	if repeatedParameter(strings.Split(spec.Endpoint.Path, "/")) {
		return unsupported(f, field(field(src, "endpoint"), "path"), "", "endpoint.path", "duplicate path parameter")
	}
	for i, n := range spec.Nodes {
		switch n.Type {
		case "call":
			if n.Method != "GET" || len(n.Headers) > 0 {
				return fmt.Errorf("node %s: unsupported call method or headers", n.ID)
			}
			// Lua binds inputs only to complete path segments.
			parts := strings.Split(n.Path, "/")
			if repeatedParameter(parts) {
				node := field(src, "nodes").Content[i]
				return unsupported(f, field(node, "path"), n.ID, "path", "duplicate path parameter")
			}
			for key := range n.Inputs {
				if !slices.Contains(parts, "{"+key+"}") {
					node := field(src, "nodes").Content[i]
					return unsupported(f, field(field(node, "inputs"), key), n.ID, "inputs."+key,
						"expected a full path parameter, check the call path and request body")
				}
			}
		case "jq":
			if len(n.JQ) > 4096 {
				return fmt.Errorf("node %s: unsupported jq mode or size", n.ID)
			}
		case "branch", "switch", "merge":
			if err := validateFlowControl(f, field(src, "nodes").Content[i], n); err != nil {
				return err
			}
		case "service_request":
		case "response":
			if n.Status != 0 && n.Status < 200 || len(n.Headers) > 0 && (len(n.Headers) != 1 || n.Headers["Content-Type"] != "application/json") {
				return fmt.Errorf("node %s: unsupported response", n.ID)
			}
		default:
			return fmt.Errorf("node %s: unsupported type %s", n.ID, n.Type)
		}
		for field := range raw[i] {
			switch field {
			case "id", "type", "service", "method", "path", "inputs", "jq", "outputMode", "status", "headers", "after", "timeoutMs", "retry",
				"then", "else", "cases", "branches", "mode", "key":
			default:
				return fmt.Errorf("node %s: unsupported field %s", n.ID, field)
			}
		}
	}

	return nil
}

var inputName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// Core validation already checked the node shape, targets and cycles.
// Kong accepts fewer call fields and caps each collection independently.
func validateFlowControl(f *flow, node *yaml.Node, n composition.Node) error {
	if n.Type != "merge" && (len(n.JQ) > 4096 || restrictedProgram(n.JQ)) {
		return unsupported(f, field(node, "jq"), n.ID, "jq", "unsupported Kong condition")
	}
	for _, name := range []string{"inputs", "then", "else", "cases", "branches"} {
		value := field(node, name)
		if value == node {
			continue
		}
		refs := value.Content
		if value.Kind == yaml.MappingNode {
			refs = nil
			for i := 1; i < len(value.Content); i += 2 {
				if name == "inputs" && !inputName.MatchString(value.Content[i-1].Value) {
					return unsupported(f, value.Content[i-1], n.ID, name, "expected a Kong input name")
				}
				refs = append(refs, value.Content[i])
			}
		} else if value.Kind == yaml.ScalarNode {
			refs = []*yaml.Node{value}
		}
		if len(refs) > 50 {
			return unsupported(f, value, n.ID, name, "maximum 50 references")
		}
		for _, ref := range refs {
			id, part, has := strings.Cut(ref.Value, ".")
			if has && id != "request" && part != "body" && part != "status" {
				return unsupported(f, ref, n.ID, name, "expected a node or a call body/status")
			}
		}
	}
	return nil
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
