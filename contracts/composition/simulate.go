package composition

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Simulate executes one mock-only case without consulting its expectations.
func Simulate(f *Document[Flow], e *Document[Environment], c Case) (Reply, error) {
	p, err := mockPlan(f, e)
	if err != nil {
		return Reply{}, err
	}
	reply, _, err := p.run(f.Spec.Endpoint, c)
	return reply, err
}

func mockPlan(f *Document[Flow], e *Document[Environment]) (*plan, error) {
	var p plan
	// URLs are checked for shape only. This plan never opens a connection.
	err := p.validate(f, e, func(string, string) bool { return true })
	return &p, err
}

func matchPath(template, path string) (map[string]any, error) {
	mismatch := fmt.Errorf("request path mismatch")
	if strings.ContainsAny(path, "?# \r\n") {
		return nil, mismatch
	}
	var pattern strings.Builder
	pattern.WriteString("^")
	pos := 0
	matches := placeholder.FindAllStringIndex(template, -1)
	for _, m := range matches {
		pattern.WriteString(regexp.QuoteMeta(template[pos:m[0]]))
		pattern.WriteString("([^/]+)")
		pos = m[1]
	}
	pattern.WriteString(regexp.QuoteMeta(template[pos:]) + "$")
	parts := regexp.MustCompile(pattern.String()).FindStringSubmatch(path)
	if parts == nil {
		return nil, mismatch
	}
	values := map[string]any{}
	for i, m := range matches {
		key := "request.path." + template[m[0]+1:m[1]-1]
		value, err := url.PathUnescape(parts[i+1])
		if err != nil || (values[key] != nil && values[key] != value) {
			return nil, mismatch
		}
		values[key] = value
	}
	return values, nil
}

func callPath(template string, inputs map[string]any) (string, error) {
	var err error
	path := placeholder.ReplaceAllStringFunc(template, func(token string) string {
		key := token[1 : len(token)-1]
		value := inputs[key]
		switch value.(type) {
		case string, int, int64, uint64, float64, bool:
			if value != "" && value != "." && value != ".." {
				return url.PathEscape(fmt.Sprint(value))
			}
		}
		err = fmt.Errorf("invalid path input %s", key)
		return ""
	})
	return path, err
}

func (p *plan) run(endpoint Endpoint, c Case) (Reply, map[string][]Endpoint, error) {
	if c.Request.Method != endpoint.Method {
		return Reply{}, nil, fmt.Errorf("request method mismatch")
	}
	values, err := matchPath(endpoint.Path, c.Request.Path)
	if err != nil {
		return Reply{}, nil, err
	}
	calls := map[string][]Endpoint{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	for _, n := range p.order {
		inputs := map[string]any{}
		for key, ref := range n.Inputs {
			inputs[key] = values[ref]
		}
		switch n.Type {
		case "call":
			path, err := callPath(n.Path, inputs)
			if err != nil {
				return Reply{}, nil, fmt.Errorf("%s: %w", n.ID, err)
			}
			attempt := len(calls[n.ID])
			if attempt >= len(c.Mocks[n.ID]) {
				return Reply{}, nil, fmt.Errorf("%s: mock sequence exhausted", n.ID)
			}
			calls[n.ID] = append(calls[n.ID], Endpoint{Method: n.Method, Path: path})
			mock := c.Mocks[n.ID][attempt]
			headers := map[string]any{}
			for k, v := range mock.Headers {
				headers[k] = v
			}
			result := map[string]any{"body": mock.Body, "headers": headers, "status": mock.Status}
			values[n.ID] = result
			for k, v := range result {
				values[n.ID+"."+k] = v
			}
		case "jq":
			value, err := RunJQ(ctx, n.JQ, n.OutputMode, inputs, 1024)
			if err != nil {
				return Reply{}, nil, fmt.Errorf("%s: %w", n.ID, err)
			}
			values[n.ID] = value
		case "response":
			return Reply{Status: n.Status, Headers: n.Headers, Body: inputs["body"]}, calls, nil
		}
	}
	return Reply{}, nil, fmt.Errorf("missing response")
}

func lowerHeaders(headers map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range headers {
		out[strings.ToLower(k)] = v
	}
	return out
}

// Test checks every case against the complete set of calls and HTTP response.
func Test(f *Document[Flow], e *Document[Environment], s *Document[Suite]) error {
	p, err := mockPlan(f, e)
	if err != nil {
		return err
	}
	if err := ValidateSuite(s, f, e); err != nil {
		return err
	}
	for _, c := range s.Spec.Cases {
		got, calls, err := p.run(f.Spec.Endpoint, c)
		if err != nil {
			return fmt.Errorf("%s: %w", c.Name, err)
		}
		for _, id := range slices.Sorted(maps.Keys(c.Expect.Calls)) {
			want := c.Expect.Calls[id]
			actual := calls[id]
			if len(actual) != want.Count {
				return fmt.Errorf("%s: expect.calls.%s.count: got %d, want %d", c.Name, id, len(actual), want.Count)
			}
			for _, call := range actual {
				if call.Method != want.Method || call.Path != want.Path {
					return fmt.Errorf("%s: expect.calls.%s method or path mismatch", c.Name, id)
				}
			}
			delete(calls, id)
		}
		if len(calls) > 0 {
			return fmt.Errorf("%s: unexpected call %s", c.Name, slices.Sorted(maps.Keys(calls))[0])
		}
		want := c.Expect.Response
		a, ea := json.Marshal(got.Body)
		b, eb := json.Marshal(want.Body)
		if got.Status != want.Status || !maps.Equal(lowerHeaders(got.Headers), lowerHeaders(want.Headers)) || ea != nil || eb != nil || !bytes.Equal(a, b) {
			return fmt.Errorf("%s: expect.response mismatch", c.Name)
		}
	}
	return nil
}
