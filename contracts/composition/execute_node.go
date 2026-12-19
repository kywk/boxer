package composition

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
)

func (n Node) failure(message string) *Failure {
	return &Failure{Code: "NODE", Category: n.Type, Node: n.ID, Message: message}
}

func (r *execution) resolveInputs(n Node) (map[string]any, error) {
	for _, id := range n.After {
		if _, err := r.resolve(id); err != nil {
			return nil, err
		}
	}
	in := map[string]any{}
	for _, k := range slices.Sorted(maps.Keys(n.Inputs)) {
		v, err := r.resolve(n.Inputs[k])
		if err != nil {
			return nil, err
		}
		in[k] = v
	}
	return in, nil
}

func (r *execution) callNode(n Node, in map[string]any) (any, error) {
	path, err := callPath(n.Path, in)
	if err != nil {
		return nil, n.failure(err.Error())
	}
	body := in["body"]
	if strings.Contains(n.Path, "{body}") {
		body = nil
	}
	v, err := r.call(n, path, body, -1, false)
	if err == nil {
		return v, nil
	}
	if cause := context.Cause(r.ctx); cause != nil {
		return nil, cause
	}
	failure := masked(err)
	var fallback any
	switch n.OnError {
	case "branch":
		fallback, err = r.resolve(n.Fallback)
		if err != nil {
			return nil, err
		}
	case "default":
		fallback = n.Default
	case "skip":
	default:
		return nil, err
	}
	return map[string]any{"body": fallback, "skipped": n.OnError == "skip", "error": failure}, nil
}

func (r *execution) jqNode(n Node, in map[string]any) (any, error) {
	value, err := RunJQ(r.ctx, n.JQ, cmp.Or(n.OutputMode, "single"), in, 1024)
	if err == errResults {
		r.stop(&Failure{Code: "JQ_LIMIT", Node: n.ID, Category: "limit", Message: err.Error()})
		return nil, context.Cause(r.ctx)
	}
	if err != nil {
		return nil, n.failure(err.Error())
	}
	if n.Type == "jq" {
		return value, nil
	}
	target := n.Else
	if n.Type == "branch" {
		b, ok := value.(bool)
		if !ok {
			return nil, n.failure("expected boolean")
		}
		if b {
			target = n.Then
		}
	} else {
		key, ok := scalarKey(value)
		if !ok {
			return nil, n.failure("expected scalar")
		}
		if ref, ok := n.Cases[key]; ok {
			target = ref
		}
	}
	return r.resolve(target)
}
