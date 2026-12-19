package composition

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Caller performs exactly one attempt and must respect ctx. Calls can overlap.
type Caller interface {
	Call(context.Context, CallRequest) (Reply, error)
}
type CallFunc func(context.Context, CallRequest) (Reply, error)

func (fn CallFunc) Call(ctx context.Context, r CallRequest) (Reply, error) { return fn(ctx, r) }

type CallRequest struct {
	Node, Service, BaseURL, Method, Path string
	Headers                              map[string]string
	Body                                 any
	Attempt                              int
	Index                                int // zero-based forEach index, otherwise -1
	Proxy                                bool
}

type Request struct {
	Endpoint
	Body    any
	Headers map[string]string
}

// Executor may be shared across requests. Keep the parsed documents immutable.
type Executor struct {
	p      *plan
	caller Caller
	local  *localCache
	mock   bool
}

func NewExecutor(f *Document[Flow], e *Document[Environment], allow func(string, string) bool, caller Caller) (*Executor, error) {
	if caller == nil {
		return nil, fmt.Errorf("missing caller")
	}
	p := new(plan)
	if err := p.validate(f, e, allow); err != nil {
		return nil, err
	}
	return &Executor{p: p, caller: caller, local: new(localCache)}, nil
}

type execution struct {
	*Executor
	ctx       context.Context
	stop      context.CancelCauseFunc
	slots     chan struct{}
	count     *atomic.Int32
	requestID func() string
	inputs    map[string]any
	nodes     map[string]func(*execution) (any, error)
}

func (x *Executor) Execute(ctx context.Context, req Request) (Reply, error) {
	f := x.p.flow
	deadline, cancel := context.WithTimeout(ctx, time.Duration(cmp.Or(f.TimeoutMS, 10000))*time.Millisecond)
	defer cancel()
	if req.Method != f.Endpoint.Method {
		return Reply{}, fmt.Errorf("request method mismatch")
	}
	values, err := matchPath(f.Endpoint.Path, req.Path)
	if err != nil {
		return Reply{}, err
	}
	values["request.body"] = req.Body
	ctx, stop := context.WithCancelCause(deadline)
	defer stop(nil)
	run := &execution{
		Executor: x, ctx: ctx, stop: stop, inputs: values,
		count: new(atomic.Int32), slots: make(chan struct{}, cmp.Or(f.MaxConcurrent, 10)),
		nodes:     map[string]func(*execution) (any, error){},
		requestID: sync.OnceValue(func() string { return logID(req.Headers) }),
	}
	reply, err := run.execute(req)
	if cause := context.Cause(ctx); cause != nil {
		return Reply{}, cause
	}
	if err != nil && f.OnError.JQ != "" {
		reply, err = run.handle(err)
		if cause := context.Cause(ctx); cause != nil {
			return Reply{}, cause
		}
	}
	return reply, err
}

func (run *execution) execute(req Request) (Reply, error) {
	x, ctx, values, f := run.Executor, run.ctx, run.inputs, run.p.flow
	var err error
	var response, serviceRequest string
	for _, n := range x.p.order {
		if n.Type == "response" {
			response = n.ID
		}
		if n.Type == "service_request" {
			serviceRequest = n.ID
		}
		// A canceled branch must not poison memoized results used outside
		// its scope. Shared nodes keep the request deadline and hard limits.
		var once sync.Once
		var value any
		var nodeErr error
		run.nodes[n.ID] = func(branch *execution) (any, error) {
			once.Do(func() {
				if x.p.consumers[n.ID] > 1 {
					branch = run
				}
				value, nodeErr = branch.eval(n)
			})
			return value, nodeErr
		}
	}
	if f.Mode == "proxy" {
		body := req.Body
		if serviceRequest != "" {
			body, err = run.resolve(serviceRequest)
			if err != nil {
				return Reply{}, err
			}
		}
		upstream := Node{ID: "service_response", Method: req.Method, Service: f.Upstream, Headers: req.Headers}
		value, err := run.call(upstream, req.Path, body, -1, true)
		if err != nil {
			return Reply{}, err
		}
		values["service_response.body"] = value["body"]
		values["service_response.status"] = value["status"]
	}
	for _, n := range x.p.order {
		if n.RequiredEffect {
			if _, err := run.resolve(n.ID); err != nil {
				return Reply{}, err
			}
		}
	}
	value, err := run.resolve(response)
	if cause := context.Cause(ctx); cause != nil {
		return Reply{}, cause
	}
	if err != nil {
		return Reply{}, err
	}
	reply := value.(Reply)
	reply.Body = copyJSON(reply.Body)
	return reply, context.Cause(ctx)
}

func (r *execution) resolve(ref string) (any, error) {
	if err := context.Cause(r.ctx); err != nil {
		return nil, err
	}
	if v, ok := r.inputs[ref]; ok {
		return v, nil
	}
	id, part, field := strings.Cut(ref, ".")
	get := r.nodes[id]
	if get == nil {
		return nil, fmt.Errorf("unresolved reference %s", ref)
	}
	value, err := get(r)
	if err != nil || !field {
		return value, err
	}
	return value.(map[string]any)[part], nil
}

func (r *execution) eval(n Node) (any, error) {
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
	fail := func(msg string) (any, error) {
		return nil, &Failure{Code: "NODE", Category: n.Type, Node: n.ID, Message: msg}
	}
	switch n.Type {
	case "cache":
		return r.cacheNode(n, in)
	case "log":
		return r.logNode(n, in), nil
	case "static":
		return n.Value, nil
	case "set":
		return in["value"], nil
	case "validation":
		if path := n.Schema.invalid(in["value"], "$"); path != "" {
			return fail("validation failed at " + path)
		}
		return in["value"], nil
	case "service_request":
		return in["body"], nil
	case "call":
		path, err := callPath(n.Path, in)
		if err != nil {
			return fail(err.Error())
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
	case "jq", "branch", "switch":
		value, err := RunJQ(r.ctx, n.JQ, cmp.Or(n.OutputMode, "single"), in, 1024)
		if err == errResults {
			r.stop(&Failure{Code: "JQ_LIMIT", Node: n.ID, Category: "limit", Message: err.Error()})
			return nil, context.Cause(r.ctx)
		}
		if err != nil {
			return fail(err.Error())
		}
		if n.Type == "jq" {
			return value, nil
		}
		target := n.Else
		if n.Type == "branch" {
			b, ok := value.(bool)
			if !ok {
				return fail("expected boolean")
			}
			if b {
				target = n.Then
			}
		} else {
			key, ok := scalarKey(value)
			if !ok {
				return fail("expected scalar")
			}
			if ref, ok := n.Cases[key]; ok {
				target = ref
			}
		}
		return r.resolve(target)
	case "merge":
		if n.Mode == "named" {
			return in, nil
		}
		var parts []any
		for _, ref := range n.Branches {
			v, err := r.resolve(ref)
			if err != nil {
				return nil, err
			}
			parts = append(parts, v)
		}
		v, err := merge(n, parts)
		if err != nil {
			return fail(err.Error())
		}
		return v, nil
	case "parallel", "allSettled", "forEach":
		return r.collect(n, in["items"])
	case "response":
		status := n.Status
		if status == 0 {
			status = r.inputs["service_response.status"].(int)
		}
		return Reply{Status: status, Headers: maps.Clone(n.Headers), Body: in["body"]}, nil
	}
	return fail("unsupported node")
}
