package composition

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const cacheFlow = `    - {id: key, type: static, value: privateKey}
    - {id: read, type: cache, operation: get, inputs: {key: key}}
    - {id: source, type: call, service: customer-api, method: GET, path: /}
    - {id: save, type: cache, operation: set, ttlMs: 5000, inputs: {key: key, value: source.body}, onError: fail}
    - {id: fresh, type: set, after: [save], inputs: {value: source.body}}
    - {id: pick, type: branch, inputs: {hit: read.hit}, jq: .hit, then: read.value, else: fresh}
    - {id: drop, type: cache, operation: delete, inputs: {key: key}, onError: fail}
    - {id: out, type: branch, inputs: {remove: request.body}, jq: .remove, then: drop.error, else: pick}
` + result

func TestLocalCache(t *testing.T) {
	f, e := documents(t, "aggregate", cacheFlow)
	var calls int
	x, err := NewExecutor(f, e, func(string, string) bool { return true }, CallFunc(func(context.Context, CallRequest) (Reply, error) {
		calls++
		return Reply{Status: 200, Body: fmt.Sprint(calls)}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		id     string
		remove bool
		want   any
	}{
		{"a", false, "1"}, {"a", false, "1"}, {"b", false, "2"}, {"a", true, nil}, {"a", false, "3"},
	} {
		got, err := x.Execute(WithCacheIdentity(context.Background(), step.id), Request{Endpoint: f.Spec.Endpoint, Body: step.remove})
		if err != nil || got.Body != step.want {
			t.Fatalf("%+v: %+v %v", step, got, err)
		}
	}
	if _, err = x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint, Body: false, Headers: map[string]string{"Authorization": "a"}}); err == nil {
		t.Fatal("accepted untrusted identity")
	}
	var c localCache
	c.apply("set", "a", []byte("a"), time.Minute, 1)
	c.apply("set", "b", []byte("b"), time.Nanosecond, 1)
	time.Sleep(time.Millisecond)
	if len(c.entries) != 1 || c.apply("get", "b", nil, 0, 1) != nil || c.bytes != 0 {
		t.Fatal("capacity or expiry")
	}
}

func TestRedisAndMock(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	f, e := documents(t, "aggregate", cacheFlow)
	e.Spec.Cache = CacheConfig{Backend: "redis", Address: ln.Addr().String()}
	if Validate(f, e, func(name, url string) bool { return name != "redis" }) == nil {
		t.Fatal("unauthorized redis")
	}
	// Mock must use fresh local storage, even with a configured Redis address.
	for _, body := range []string{"first", "second"} {
		got, err := Simulate(f, e, Case{Identity: "subject", Request: f.Spec.Endpoint, RequestBody: false, Mocks: map[string][]Reply{"source": {{Status: 200, Body: body}}}})
		if err != nil || got.Body != body {
			t.Fatal(got, err)
		}
	}
	done := make(chan error, 1)
	go func() {
		var key string
		for i, reply := range []string{"$-1\r\n", "+OK\r\n", "$3\r\n\"v\"\r\n", ":1\r\n", "-ERR secret\r\n", "-ERR secret\r\n"} {
			conn, err := ln.Accept()
			if err != nil {
				done <- err
				return
			}
			conn.SetDeadline(time.Now().Add(time.Second))
			reader := bufio.NewReader(conn)
			var count int
			fmt.Fscanf(reader, "*%d\r\n", &count)
			var args []string
			for range count {
				var size int
				fmt.Fscanf(reader, "$%d\r\n", &size)
				b := make([]byte, size+2)
				io.ReadFull(reader, b)
				args = append(args, string(b[:size]))
			}
			if i == 0 && len(args) == 2 {
				key = args[1]
			}
			want := []string{"GET", "SET", "GET", "DEL", "GET", "SET"}[i] + " " + key
			if i == 1 || i == 5 {
				want += " \"v\" PX 5000"
			}
			if !strings.HasPrefix(key, "boxer:v1:") || strings.Contains(key, "subject") || strings.Join(args, " ") != want {
				conn.Close()
				done <- fmt.Errorf("got %q, want %q", args, want)
				return
			}
			io.WriteString(conn, reply)
			conn.Close()
		}
		done <- nil
	}()
	var calls int
	for i, remove := range []bool{false, false, true, false} {
		x, err := NewExecutor(f, e, func(string, string) bool { return true }, CallFunc(func(context.Context, CallRequest) (Reply, error) {
			calls++
			return Reply{Status: 200, Body: "v"}, nil
		}))
		if err != nil {
			t.Fatal(err)
		}
		got, err := x.Execute(WithCacheIdentity(context.Background(), "subject"), Request{Endpoint: f.Spec.Endpoint, Body: remove})
		if i == 3 {
			if err == nil || strings.Contains(err.Error(), "secret") {
				t.Fatal(err)
			}
		} else if err != nil || !remove && got.Body != "v" {
			t.Fatal(i, got, err)
		}
	}
	select {
	case err := <-done:
		if err != nil || calls != 2 {
			t.Fatal(err, calls)
		}
	case <-time.After(time.Second):
		t.Fatal("missing redis command")
	}
}

const handler = "\n  onError: {jq: '{status: 502, headers: {\"X-Code\": .error.code}, body: .error.node}'}"

func TestLogAndRecovery(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	f, e := documents(t, "aggregate"+handler, `    - {id: audit, type: log, requiredEffect: true, inputs: {payload: request.body}}
`+call+finish)
	x, err := NewExecutor(f, e, func(string, string) bool { return true }, CallFunc(func(context.Context, CallRequest) (Reply, error) { return Reply{}, errors.New("secret") }))
	if err != nil {
		t.Fatal(err)
	}
	got, err := x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint, Body: map[string]any{"token": "secret"}, Headers: map[string]string{"X-Request-ID": "secret"}})
	if err != nil || got.Status != 502 || got.Headers["X-Code"] != "TRANSPORT" || got.Body != "source" || strings.Contains(buf.String(), "secret") || !strings.Contains(buf.String(), "requestId") || !strings.Contains(buf.String(), "REDACTED") {
		t.Fatal(got, err, buf.String())
	}
	if _, err := Simulate(f, e, Case{Request: f.Spec.Endpoint}); !errors.Is(err, errMock) {
		t.Fatal(err)
	}
	f.Spec.OnError.JQ = `error("secret")`
	_, err = Simulate(f, e, Case{Request: f.Spec.Endpoint, Mocks: map[string][]Reply{"source": {{Status: 500}}}})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Code != "ON_ERROR" || strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
}

func TestFailFastRecovery(t *testing.T) {
	f, e := documents(t, "aggregate\n  maxConcurrent: 2"+handler, call+`}
    - {id: slow, type: call, service: customer-api, method: GET, path: /}
    - {id: late, type: call, service: customer-api, method: GET, path: /}
    - {id: out, type: parallel, failFast: true, branches: [source, slow, late]}
`+result)
	started := make(chan struct{})
	var canceled, late atomic.Bool
	x, err := NewExecutor(f, e, func(string, string) bool { return true }, CallFunc(func(ctx context.Context, req CallRequest) (Reply, error) {
		switch req.Node {
		case "slow":
			close(started)
			<-ctx.Done()
			canceled.Store(errors.Is(ctx.Err(), context.Canceled))
		case "source":
			<-started
		default:
			late.Store(true)
		}
		return Reply{Status: 503}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := x.Execute(context.Background(), Request{Endpoint: f.Spec.Endpoint})
	if err != nil || got.Body != "source" || !canceled.Load() || late.Load() {
		t.Fatal(got, err)
	}
}

func TestRuntimeValidation(t *testing.T) {
	for _, node := range []string{
		"type: cache, operation: delete, inputs: {key: request.body}",
		"type: cache, operation: set, ttlMs: 0, onError: ignore, inputs: {key: request.body, value: request.body}",
		"type: parallel, mode: allSettled, branches: [request.body], failFast: true",
		"type: mock",
	} {
		f, e := documents(t, "aggregate", "    - {id: out, "+node+"}\n"+result)
		if Validate(f, e, nil) == nil {
			t.Fatal(node)
		}
	}
}

func TestCacheNamespaces(t *testing.T) {
	key := func(env, workspace, flow, group string) string {
		p := plan{environment: env, workspace: workspace, name: flow, cache: CacheConfig{SharedGroup: group}}
		k, err := p.cacheKey("user", "item")
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	base := key("dev", "", "a", "")
	for _, other := range []string{key("prod", "", "a", ""), key("dev", "team", "a", ""), key("dev", "", "b", ""), key("dev", "", "a", "a")} {
		if base == other {
			t.Fatal("cache collision")
		}
	}
	if key("dev", "", "a", "team") != key("dev", "", "b", "team") {
		t.Fatal("explicit sharing failed")
	}
}

func TestCacheIgnoredFailureAndNumbers(t *testing.T) {
	f, e := documents(t, "aggregate", `    - {id: save, type: cache, operation: set, onError: ignore, inputs: {key: request.body, value: request.body}}
    - {id: read, type: cache, operation: get, after: [save], inputs: {key: request.body}}
    - {id: out, type: merge, mode: named, inputs: {value: read.value, failure: save.error}}
`+result)
	for _, id := range []string{"", "subject"} {
		got, err := Simulate(f, e, Case{Identity: id, Request: f.Spec.Endpoint, RequestBody: int64(9007199254740993)})
		if err != nil {
			t.Fatal(err)
		}
		obj := got.Body.(map[string]any)
		if id == "" && obj["failure"] == nil || id != "" && fmt.Sprint(obj["value"]) != "9007199254740993" {
			t.Fatal(obj)
		}
	}
}

func TestFailFastSharedResult(t *testing.T) {
	f, e := documents(t, "aggregate", call+`}
    - {id: shared, type: call, service: customer-api, method: GET, path: /}
    - {id: group, type: parallel, failFast: true, branches: [source, shared.body]}
    - {id: out, type: allSettled, branches: [group, shared.body]}
`+result)
	got, err := Simulate(f, e, Case{Request: f.Spec.Endpoint, Mocks: map[string][]Reply{"source": {{Status: 503}}, "shared": {{Status: 200, Body: "ok", DelayMS: 10}}}})
	if err != nil {
		t.Fatal(err)
	}
	results := got.Body.([]any)
	if results[0].(map[string]any)["status"] != "rejected" || results[1].(map[string]any)["value"] != "ok" {
		t.Fatal(results)
	}
}
