package composition

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Simulate executes one mock-only case without consulting its expectations.
func Simulate(f *Document[Flow], e *Document[Environment], c Case) (Reply, error) {
	return simulate(f, e, c, nil)
}

func simulate(f *Document[Flow], e *Document[Environment], c Case, trace *[]MockCall) (Reply, error) {
	p, err := mockPlan(f, e)
	if err != nil {
		return Reply{}, err
	}
	reply, _, err := p.run(c, trace)
	return reply, err
}

// MockCall records only dispatched attempts, without paths or payloads.
type MockCall struct {
	Node    string `json:"node"`
	Attempt int    `json:"attempt"`
	Index   int    `json:"index"`
}

// SimulateWithTrace preserves the mock dispatch log even when execution fails.
func SimulateWithTrace(f *Document[Flow], e *Document[Environment], c Case) (Reply, []MockCall, error) {
	trace := []MockCall{}
	reply, err := simulate(f, e, c, &trace)
	return reply, trace, err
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

var errMock = errors.New("mock sequence exhausted")

func (p *plan) run(c Case, trace *[]MockCall) (Reply, map[string][]Endpoint, error) {
	// Reserve fixed attempt slots per input so scheduling cannot swap samples.
	strides := map[string]int{}
	for _, n := range p.order {
		if n.Type == "forEach" && n.Concurrency > 1 {
			strides[n.ID] = cmp.Or(n.Retry.MaxAttempts, 1)
		}
	}
	var mu sync.Mutex
	calls := map[string][]Endpoint{}
	mock := CallFunc(func(ctx context.Context, req CallRequest) (Reply, error) {
		mu.Lock()
		index := len(calls[req.Node])
		calls[req.Node] = append(calls[req.Node], Endpoint{req.Method, req.Path})
		if trace != nil {
			*trace = append(*trace, MockCall{Node: req.Node, Attempt: req.Attempt, Index: req.Index})
		}
		mu.Unlock()
		if stride := strides[req.Node]; stride != 0 {
			index = req.Index*stride + req.Attempt - 1
		}
		replies := c.Mocks[req.Node]
		if index >= len(replies) {
			if !c.RepeatLast || len(replies) == 0 {
				return Reply{}, errMock
			}
			index = len(replies) - 1
		}
		reply := replies[index]
		if reply.DelayMS < 0 || reply.Status < 100 || reply.Status > 599 {
			return Reply{}, fmt.Errorf("%w: invalid sample", errMock)
		}
		return reply, wait(ctx, time.Duration(min(reply.DelayMS, 10001))*time.Millisecond)
	})
	x := Executor{p: p, caller: mock, mock: true, local: new(localCache)}
	reply, err := x.Execute(WithCacheIdentity(context.Background(), c.Identity), Request{Endpoint: c.Request, Body: c.RequestBody})
	return reply, calls, err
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
		got, calls, err := p.run(c, nil)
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
				pathOK := call.Path == want.Path
				if strings.Contains(want.Path, "{item}") {
					_, err := matchPath(want.Path, call.Path)
					pathOK = err == nil
				}
				if call.Method != want.Method || !pathOK {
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
