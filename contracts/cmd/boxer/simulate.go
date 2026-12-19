package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/boxer/contracts/composition"
)

// Keep the response on stdout for B2 clients. Emit only node identifiers,
// attempt numbers and budget usage on stderr, never request data or URLs.
func simulate(f *flow, e *environment, c composition.Case) (composition.Reply, error) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	var mu sync.Mutex
	counts := map[string]int{}
	strides := map[string]int{}
	for _, n := range f.Spec.Nodes {
		if n.Type == "forEach" && n.Concurrency > 1 {
			strides[n.ID] = cmp.Or(n.Retry.MaxAttempts, 1)
		}
	}
	total := 0
	mock := composition.CallFunc(func(callCtx context.Context, r composition.CallRequest) (composition.Reply, error) {
		mu.Lock()
		index := counts[r.Node]
		counts[r.Node]++
		total++
		fmt.Fprintf(os.Stderr, "mock node=%s attempt=%d index=%d calls=%d/%d\n", r.Node, r.Attempt, r.Index, total, cmp.Or(f.Spec.MaxCalls, 30))
		mu.Unlock()
		// Parallel forEach samples are grouped by item, independent of scheduling.
		if stride := strides[r.Node]; stride != 0 {
			index = r.Index*stride + r.Attempt - 1
		}
		replies := c.Mocks[r.Node]
		if index >= len(replies) && c.RepeatLast && len(replies) > 0 {
			index = len(replies) - 1
		}
		if index >= len(replies) {
			err := fmt.Errorf("%s attempt %d: mock sequence exhausted", r.Node, r.Attempt)
			cancel(err)
			return composition.Reply{}, err
		}
		reply := replies[index]
		if reply.DelayMS < 0 || reply.Status < 100 || reply.Status > 599 {
			err := fmt.Errorf("%s attempt %d: invalid mock", r.Node, r.Attempt)
			cancel(err)
			return composition.Reply{}, err
		}
		select {
		case <-callCtx.Done():
			return composition.Reply{}, context.Cause(callCtx)
		case <-time.After(time.Duration(min(reply.DelayMS, 10001)) * time.Millisecond):
			return reply, nil
		}
	})
	x, err := composition.NewExecutor(f, e, func(name, url string) bool { return e.Spec.Services[name].URL == url }, mock)
	if err != nil {
		return composition.Reply{}, err
	}
	fmt.Fprintf(os.Stderr, "budget timeoutMs=%d maxCalls=%d maxConcurrent=%d\n", cmp.Or(f.Spec.TimeoutMS, 10000), cmp.Or(f.Spec.MaxCalls, 30), cmp.Or(f.Spec.MaxConcurrent, 10))
	reply, err := x.Execute(ctx, composition.Request{Endpoint: c.Request, Body: c.RequestBody})
	if cause := context.Cause(ctx); cause != nil {
		return composition.Reply{}, cause
	}
	for key := range reply.Headers {
		if sensitive.MatchString(key) {
			reply.Headers[key] = "***"
		}
	}
	mask(reply.Body)
	return reply, err
}

var sensitive = regexp.MustCompile(`(?i)authorization|cookie|password|secret|token|api[_-]?key`)

func mask(value any) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if sensitive.MatchString(key) {
				v[key] = "***"
			} else {
				mask(item)
			}
		}
	case []any:
		for _, item := range v {
			mask(item)
		}
	}
}
