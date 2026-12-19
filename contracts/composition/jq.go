package composition

import (
	"context"
	"errors"

	"github.com/itchyny/gojq"
)

func compile(expr string) (*gojq.Code, error) {
	q, err := gojq.Parse(expr)
	if err != nil {
		return nil, errors.New("invalid jq syntax")
	}
	code, err := gojq.Compile(q)
	if err != nil {
		return nil, errors.New("cannot compile jq")
	}
	return code, nil
}

// RunJQ applies composition output semantics. Use a deadline for untrusted
// streams. maxResults bounds array cardinality, not individual value size.
func RunJQ(ctx context.Context, expr, mode string, input map[string]any, maxResults int) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if mode != "single" && mode != "first" && mode != "array" {
		return nil, errors.New("unsupported output mode")
	}
	if mode == "array" && maxResults < 1 {
		return nil, errors.New("array requires positive limit")
	}
	code, err := compile(expr)
	if err != nil {
		return nil, err
	}
	iter := code.RunWithContext(ctx, input)
	values := []any{}
	for {
		v, ok := iter.Next()
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		if _, bad := v.(error); bad {
			return nil, errors.New("jq evaluation failed")
		}
		switch mode {
		case "first":
			return v, nil
		case "single":
			if len(values) > 0 {
				return nil, errors.New("multiple jq results")
			}
		case "array":
			if len(values) >= maxResults {
				return nil, errors.New("jq result limit exceeded")
			}
		}
		values = append(values, v)
	}
	if mode == "array" {
		return values, nil
	}
	if len(values) == 0 {
		return nil, errors.New("no jq result")
	}
	return values[0], nil
}
