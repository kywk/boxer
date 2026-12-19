package composition

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sync"
	"sync/atomic"
)

func scalarKey(v any) (string, bool) {
	switch v.(type) {
	case int, int64, uint64, float64, bool, string:
		return fmt.Sprint(v), true
	}
	return "", false
}

func (s Schema) valid() bool {
	if s.Type != "object" {
		return s.Required == nil && s.Properties == nil && slices.Contains([]string{"null", "number", "integer", "boolean", "string", "array"}, s.Type)
	}
	for _, child := range s.Properties {
		if !child.valid() {
			return false
		}
	}
	return true
}

func (s Schema) invalid(value any, path string) string {
	switch v := value.(type) {
	case map[string]any:
		if s.Type != "object" {
			return path
		}
		for _, k := range s.Required {
			if _, ok := v[k]; !ok {
				return path + "." + k
			}
		}
		for _, k := range slices.Sorted(maps.Keys(s.Properties)) {
			if field, ok := v[k]; ok {
				if p := s.Properties[k].invalid(field, path+"."+k); p != "" {
					return p
				}
			}
		}
		return ""
	case []any:
		if s.Type == "array" {
			return ""
		}
	case string:
		if s.Type == "string" {
			return ""
		}
	case bool:
		if s.Type == "boolean" {
			return ""
		}
	case nil:
		if s.Type == "null" {
			return ""
		}
	case int, int64, uint64:
		if s.Type == "integer" || s.Type == "number" {
			return ""
		}
	case float64:
		if s.Type == "number" || s.Type == "integer" && math.Trunc(v) == v {
			return ""
		}
	}
	return path
}

func merge(n Node, parts []any) (any, error) {
	obj := map[string]any{}
	out := []any{}
	rows := map[any]map[string]any{}
	for _, part := range parts {
		if n.Mode == "object" {
			m, ok := part.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("expected object")
			}
			maps.Copy(obj, m)
			continue
		}
		a, ok := part.([]any)
		if !ok {
			return nil, fmt.Errorf("expected array")
		}
		if n.Mode == "array" {
			out = append(out, a...)
			continue
		}
		for _, item := range a {
			row, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("expected row")
			}
			k := row[n.Key]
			if _, ok := scalarKey(k); !ok {
				return nil, fmt.Errorf("missing or invalid merge key")
			}
			if rows[k] == nil {
				rows[k] = map[string]any{}
				out = append(out, rows[k])
			}
			maps.Copy(rows[k], row)
		}
	}
	if n.Mode == "object" {
		return obj, nil
	}
	return out, nil
}

func (r *execution) item(n Node, v any, i int) (any, error) {
	in := map[string]any{"item": v, "index": i}
	if n.Service == "" {
		value, err := RunJQ(r.ctx, n.JQ, "single", in, 1024)
		if err != nil {
			return nil, &Failure{Code: "JQ", Category: "forEach", Node: n.ID, Message: err.Error()}
		}
		return value, nil
	}
	path, err := callPath(n.Path, in)
	if err != nil {
		return nil, &Failure{Code: "PATH", Category: "forEach", Node: n.ID, Message: err.Error()}
	}
	reply, err := r.call(n, path, nil, i, false)
	if err != nil {
		return nil, err
	}
	return reply["body"], nil
}

func (r *execution) collect(n Node, input any) (any, error) {
	size, workers := len(n.Branches), 10
	policy := "fail"
	var items []any
	if n.Type == "forEach" {
		var ok bool
		items, ok = input.([]any)
		if !ok {
			return nil, &Failure{Code: "ITEM_TYPE", Category: n.Type, Node: n.ID, Message: "expected array"}
		}
		if len(items) > cmp.Or(n.MaxItems, 20) {
			r.stop(&Failure{Code: "ITEM_LIMIT", Category: "limit", Node: n.ID, Message: "item limit exceeded"})
			return nil, context.Cause(r.ctx)
		}
		size, workers, policy = len(items), cmp.Or(n.Concurrency, 1), cmp.Or(n.OnError, "fail")
	} else if n.Type == "allSettled" || n.Mode == "allSettled" {
		policy = "settled"
	}
	var cancel context.CancelCauseFunc
	if n.FailFast {
		branch := *r
		branch.ctx, cancel = context.WithCancelCause(r.ctx)
		defer cancel(nil)
		r = &branch
		workers = cmp.Or(r.p.flow.MaxConcurrent, 10)
	}
	values := make([]any, size)
	errs := make([]error, size)
	var next atomic.Int32
	var stopped atomic.Bool
	var wg sync.WaitGroup
	for range min(size, workers) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !stopped.Load() && r.ctx.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= size {
					return
				}
				if n.Type == "forEach" {
					values[i], errs[i] = r.item(n, items[i], i)
				} else {
					values[i], errs[i] = r.resolve(n.Branches[i])
				}
				if errs[i] != nil && cancel != nil {
					stopped.Store(true)
					cancel(errs[i])
				}
				if errs[i] != nil && policy == "fail" && n.Type == "forEach" {
					stopped.Store(true)
				}
			}
		}()
	}
	wg.Wait()
	if cause := context.Cause(r.ctx); cause != nil {
		return nil, cause
	}
	out := make([]any, 0, size)
	for i, v := range values {
		if err := errs[i]; err != nil {
			switch policy {
			case "skip":
				continue
			case "default":
				v = n.Default
			case "settled":
				v = map[string]any{"status": "rejected", "error": masked(err)}
			default:
				return nil, err
			}
		} else if policy == "settled" {
			v = map[string]any{"status": "fulfilled", "value": v}
		}
		out = append(out, v)
	}
	return out, nil
}
