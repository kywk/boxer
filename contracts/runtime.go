package contracts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	errInput     = errors.New("invalid input")
	errMapping   = errors.New("evaluation failed")
	errLimit     = errors.New("resource limit")
	errBody      = errors.New("response too large")
	errTransient = errors.New("temporary upstream failure")
)

type execution struct {
	*executable
	ctx     context.Context
	stop    context.CancelCauseFunc
	id      string
	auth    []stepAuth
	budget  budget
	key     []byte
	calls   atomic.Int32
	slots   chan struct{}
	workers chan struct{}
}

func (p *executable) execute(parent context.Context, r *http.Request, auth []stepAuth, b budget, key []byte) (json.RawMessage, error) {
	ctx, stop := context.WithCancelCause(parent)
	defer stop(nil)
	id, _ := pathID(r)
	// Serial plans use the same input for every step. Reject invalid input
	// before even a static first step can issue a request.
	if p.Program == nil && id == "" {
		for _, step := range p.Steps {
			if strings.Contains(step.URL, "{id}") {
				return nil, errInput
			}
		}
	}
	x := execution{executable: p, budget: b, key: key, ctx: ctx, stop: stop, id: id, auth: auth, slots: make(chan struct{}, 10), workers: make(chan struct{}, 9)}
	body, err := x.respond(p.main)
	if err != nil && ctx.Err() == nil && p.rescue != nil && !errors.Is(err, errInput) {
		body, err = x.respond(p.rescue)
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return body, err
}

func (x *execution) respond(b block) (json.RawMessage, error) {
	vars := values{}
	if err := x.run(b, vars); err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	size := 0
	for k, e := range x.fields {
		v, err := e.eval(vars)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(v)
		size += len(raw)
		if err != nil || size > 2*maxBody {
			x.stop(errMapping)
			return nil, errMapping
		}
		if x.Response.Body[0] == '"' {
			return raw, nil
		}
		fields[k] = raw
	}
	return json.Marshal(fields)
}

func (x *execution) run(b block, vars values) error {
	for _, n := range b {
		if err := context.Cause(x.ctx); err != nil {
			return err
		}
		v, err := n.expr.eval(vars)
		if err != nil {
			return err
		}
		switch n.op {
		case "set":
			vars[n.id] = v
		case "call":
			vars[n.id], err = x.call(n, v, vars)
		case "if":
			test, ok := v.(bool)
			if !ok {
				return errMapping
			}
			i := 0
			if !test {
				i = 1
			}
			err = x.run(n.branches[i], vars)
		case "switch":
			key, ok := v.(string)
			if !ok {
				return errMapping
			}
			err = x.run(n.branches[n.cases[key]], vars)
		case "fork":
			results := make([]values, len(n.branches))
			err = x.parallel(len(results), len(results), func(i int) error {
				results[i] = maps.Clone(vars)
				return x.run(n.branches[i], results[i])
			})
			if err == nil {
				for _, out := range results {
					for k, val := range out {
						if _, exists := vars[k]; !exists {
							vars[k] = val
						}
					}
				}
			}
		case "each":
			items, ok := v.([]any)
			if !ok {
				return errMapping
			}
			if len(items) > 20 {
				x.stop(errLimit)
				return errLimit
			}
			out := make([]any, len(items))
			var size atomic.Int64
			err = x.parallel(len(items), n.concurrency, func(i int) error {
				local := maps.Clone(vars)
				local["item"], local["index"] = items[i], json.Number(strconv.Itoa(i))
				if err := x.run(n.branches[0], local); err != nil {
					return err
				}
				value, err := n.yield.eval(local)
				if err != nil {
					return err
				}
				raw, err := json.Marshal(value)
				if err != nil || size.Add(int64(len(raw))) > 2*maxBody {
					x.stop(errLimit)
					return errLimit
				}
				out[i] = value
				return nil
			})
			vars[n.id] = out
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// The caller always drains work too. Nested fan-out cannot deadlock waiting
// for a worker held by its parent, or create an unbounded goroutine tree.
func (x *execution) parallel(count, limit int, fn func(int) error) error {
	errs := make([]error, count)
	var next atomic.Int32
	work := func() {
		for x.ctx.Err() == nil {
			i := int(next.Add(1)) - 1
			if i >= count {
				return
			}
			errs[i] = fn(i)
		}
	}
	var wg sync.WaitGroup
spawn:
	for i := 1; i < min(limit, count); i++ {
		select {
		case x.workers <- struct{}{}:
			wg.Add(1)
			go func() { defer wg.Done(); work(); <-x.workers }()
		default:
			break spawn
		}
	}
	work()
	wg.Wait()
	if err := context.Cause(x.ctx); err != nil {
		return err
	}
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func (x *execution) call(n instruction, arg any, vars values) (any, error) {
	s := x.Steps[n.step]
	id := x.id
	if n.expr.kind != unknown || n.expr.path != nil {
		str, _ := arg.(string)
		id, _ = encodeID(str)
		if id == "" {
			return nil, errMapping
		}
	}
	if id == "" && strings.Contains(s.URL, "{id}") {
		return nil, errInput
	}
	target := strings.Replace(s.URL, "{id}", id, 1)
	delay := s.DelayMs
	if delay == 0 {
		delay = 100
	}
	var err error
	for attempt := 0; attempt < max(1, s.MaxAttempts); attempt++ {
		if attempt > 0 {
			select {
			case <-x.ctx.Done():
				return nil, context.Cause(x.ctx)
			case <-time.After(time.Duration(delay) * time.Millisecond):
			}
		}
		var data json.RawMessage
		data, err = x.attempt(target, x.auth[n.step], s)
		if err == nil {
			return decode(data)
		}
		if x.ctx.Err() != nil {
			return nil, context.Cause(x.ctx)
		}
		if !retryable(err) {
			break
		}
	}
	if s.Optional {
		return x.fallback[n.step], nil
	}
	if len(n.branches) > 0 {
		local := maps.Clone(vars)
		if err := x.run(n.branches[0], local); err != nil {
			return nil, err
		}
		return local[n.id], nil
	}
	return nil, err
}

func retryable(err error) bool {
	var dns *net.DNSError
	return timedOut(err) || errors.Is(err, errTransient) || errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNREFUSED) || errors.As(err, &dns) && dns.IsTemporary
}

func (x *execution) attempt(target string, auth stepAuth, s Step) (json.RawMessage, error) {
	select {
	case x.slots <- struct{}{}:
		defer func() { <-x.slots }()
	case <-x.ctx.Done():
		return nil, context.Cause(x.ctx)
	}
	if err := context.Cause(x.ctx); err != nil {
		return nil, err
	}
	cost := int32(1)
	if auth.oauth != nil {
		cost++ // Reserve the token exchange and resource call together.
	}
	var child budget
	if s.NestedFlowID != "" {
		child.depth = x.budget.depth + 1
		switch child.depth {
		case 2:
			child.limit = childCalls
		case 3:
			child.limit = grandchildCalls
		default:
			x.stop(errLimit)
			return nil, errLimit
		}
		cost += child.limit
	}
	if x.calls.Add(cost) > x.budget.limit {
		x.stop(errLimit)
		return nil, errLimit
	}
	ms := s.TimeoutMs
	if ms == 0 {
		ms = 3000
	}
	ctx, cancel := context.WithTimeout(x.ctx, time.Duration(ms)*time.Millisecond)
	defer cancel()
	var signature string
	if s.NestedFlowID != "" {
		child.deadline, _ = ctx.Deadline()
		if child.deadline.UnixMilli() <= time.Now().UnixMilli() {
			return nil, context.DeadlineExceeded
		}
		signature = signedBudget(x.key, s.NestedFlowID, child)
	}
	data, err := fetch(ctx, target, auth, signature)
	if errors.Is(err, errBody) {
		x.stop(err)
	}
	return data, err
}
