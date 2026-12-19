package composition

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrResponseTooLarge lets a streaming adapter stop before decoding an oversized body.
var ErrResponseTooLarge = errors.New("response exceeds 2 MiB")

type Failure struct {
	Code, Category, Node, Message string
	Retryable                     bool
	Attempt, Status               int
}

func (f *Failure) Error() string {
	return fmt.Sprintf("%s: %s (%s, attempt %d, status %d)", f.Node, f.Message, f.Code, f.Attempt, f.Status)
}
func masked(err error) map[string]any {
	var f *Failure
	if !errors.As(err, &f) {
		return map[string]any{"code": "FAILED"}
	}
	return map[string]any{"code": f.Code, "category": f.Category, "node": f.Node, "attempt": f.Attempt, "status": f.Status, "retryable": f.Retryable}
}

func wait(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return context.Cause(ctx)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-t.C:
		return nil
	}
}

func retryDelay(policy Retry, attempt int, headers map[string]string) time.Duration {
	d := time.Duration(policy.BackoffMS) * time.Millisecond
	if policy.Exponential {
		d <<= attempt - 1
	}
	if policy.Jitter && d > 0 {
		d = rand.N(d)
	}
	s := strings.TrimSpace(lowerHeaders(headers)["retry-after"])
	if seconds, err := strconv.ParseUint(s, 10, 64); err == nil {
		return max(d, time.Duration(min(seconds, 11))*time.Second)
	}
	if date, err := http.ParseTime(s); err == nil {
		return max(d, time.Until(date))
	}
	return d
}

func (r *execution) attempt(req CallRequest, timeout time.Duration) (Reply, time.Duration, error) {
	select {
	case r.slots <- struct{}{}:
	case <-r.ctx.Done():
		return Reply{}, 0, context.Cause(r.ctx)
	}
	defer func() { <-r.slots }()
	if err := context.Cause(r.ctx); err != nil {
		return Reply{}, 0, err
	}
	if r.count.Add(1) > int32(cmp.Or(r.p.flow.MaxCalls, 30)) {
		r.stop(&Failure{Code: "CALL_LIMIT", Node: req.Node, Category: "limit", Message: "call limit exceeded", Attempt: req.Attempt})
		return Reply{}, 0, context.Cause(r.ctx)
	}
	ctx, cancel := context.WithTimeout(r.ctx, timeout)
	defer cancel()
	start := time.Now()
	reply, err := r.caller.Call(ctx, req)
	elapsed := time.Since(start)
	if errors.Is(err, ErrResponseTooLarge) {
		r.stop(&Failure{Code: "BODY_LIMIT", Node: req.Node, Category: "limit", Message: ErrResponseTooLarge.Error(), Attempt: req.Attempt})
	}
	if ctx.Err() != nil || elapsed >= timeout {
		err = context.DeadlineExceeded
	}
	if errors.Is(err, errMock) {
		r.stop(fmt.Errorf("%s: %w", req.Node, err))
	}
	if err == nil {
		b, e := json.Marshal(reply.Body)
		if e != nil || len(b) > 2<<20 {
			r.stop(&Failure{Code: "BODY_LIMIT", Node: req.Node, Category: "limit", Message: "invalid or oversized response", Attempt: req.Attempt})
		}
	}
	if cause := context.Cause(r.ctx); cause != nil {
		return Reply{}, 0, cause
	}
	return reply, elapsed, err
}

func (r *execution) call(n Node, path string, body any, index int, proxy bool) (map[string]any, error) {
	req := CallRequest{Node: n.ID, Service: n.Service, BaseURL: r.p.services[n.Service].URL, Method: n.Method, Path: path, Headers: n.Headers, Body: body, Index: index, Proxy: proxy}
	for i := 1; ; i++ {
		req.Attempt = i
		reply, elapsed, err := r.attempt(req, time.Duration(cmp.Or(n.TimeoutMS, 3000))*time.Millisecond)
		if cause := context.Cause(r.ctx); cause != nil {
			return nil, cause
		}
		status := reply.Status
		f := &Failure{Node: n.ID, Attempt: i, Category: "http", Status: status}
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			f.Code, f.Message, f.Retryable = "TIMEOUT", "call timeout", true
		case err != nil:
			f.Code, f.Message, f.Retryable = "TRANSPORT", "transport failed", true
		case status < 100 || status > 599:
			f.Code, f.Message = "INVALID_STATUS", "invalid HTTP status"
		case proxy || status >= 200 && status < 300 || slices.Contains(n.SuccessStatuses, status):
			h := map[string]any{}
			for k, v := range reply.Headers {
				h[k] = v
			}
			return map[string]any{"status": status, "headers": h, "body": reply.Body, "durationMs": int(elapsed.Milliseconds()), "error": nil, "skipped": false}, nil
		default:
			f.Code, f.Message, f.Retryable = "HTTP_STATUS", "unexpected HTTP status", status == 408 || status == 429 || status >= 500
		}
		if !f.Retryable || i >= n.Retry.MaxAttempts {
			return nil, f
		}
		d := retryDelay(n.Retry, i, reply.Headers)
		if end, ok := r.ctx.Deadline(); ok && d >= time.Until(end) {
			return nil, f
		}
		if err := wait(r.ctx, d); err != nil {
			return nil, err
		}
	}
}
