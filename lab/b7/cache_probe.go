// Exercise the shared executor's Redis adapter against a private RESP2 fixture.
// The source calls use the active-only suite's mock replies.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/boxer/contracts/composition"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func read[T composition.Flow | composition.Environment | composition.Suite](dir, name string) *composition.Document[T] {
	data, err := os.ReadFile(filepath.Join(dir, name))
	check(err)
	doc, err := composition.Parse[T](name, data)
	check(err)
	return doc
}

func getOnce(listener *net.TCPListener, body []byte, disconnect bool) error {
	if err := listener.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		return err
	}
	conn, err := listener.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(time.Second)); err != nil {
		return err
	}
	reader := bufio.NewReader(conn)
	lines := make([]string, 5)
	for i := range lines {
		lines[i], err = reader.ReadString('\n')
		if err != nil {
			return err
		}
	}
	if lines[0] != "*2\r\n" || lines[1] != "$3\r\n" || lines[2] != "GET\r\n" ||
		lines[3] != "$73\r\n" || len(lines[4]) != 75 || !strings.HasPrefix(lines[4], "boxer:v1:") {
		return fmt.Errorf("unexpected Redis command")
	}
	if disconnect {
		return nil // 收到 GET 後直接關閉 TCP，客戶端讀取時收到 EOF。
	}
	_, err = fmt.Fprintf(conn, "$%d\r\n%s\r\n", len(body), body)
	return err
}

func main() {
	dir := os.Args[1]
	flow := read[composition.Flow](dir, "cache-flow.yaml")
	env := read[composition.Environment](dir, "environment.yaml")
	suite := read[composition.Suite](dir, "tests.yaml")
	sample := suite.Spec.Cases[0]
	if sample.Name != "active-only" {
		log.Fatal("expected active-only")
	}
	expected, err := json.Marshal(sample.Expect.Response.Body)
	check(err)
	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	check(err)
	defer listener.Close()
	env.Spec.Cache = composition.CacheConfig{Backend: "redis", Address: listener.Addr().String(), Public: true}
	allow := func(name, dest string) bool {
		if name == "redis" {
			return dest == "redis://"+listener.Addr().String()
		}
		service, exists := env.Spec.Services[name]
		return exists && dest == service.URL
	}
	var mu sync.Mutex
	calls := map[string]int{}
	caller := composition.CallFunc(func(ctx context.Context, req composition.CallRequest) (composition.Reply, error) {
		want, ok := sample.Expect.Calls[req.Node]
		if !ok || want.Method != req.Method || want.Path != req.Path || req.Attempt != 1 {
			return composition.Reply{}, fmt.Errorf("unexpected source call")
		}
		mu.Lock()
		calls[req.Node]++
		mu.Unlock()
		reply := sample.Mocks[req.Node][0]
		select {
		case <-time.After(time.Duration(reply.DelayMS) * time.Millisecond):
			return reply, nil
		case <-ctx.Done():
			return composition.Reply{}, ctx.Err()
		}
	})
	executor, err := composition.NewExecutor(flow, env, allow, caller)
	check(err)
	for _, phase := range []struct {
		name       string
		disconnect bool
	}{{"cache-hit", false}, {"cache-disconnected", true}, {"cache-recovered", false}} {
		done := make(chan error, 1)
		go func() { done <- getOnce(listener, expected, phase.disconnect) }()
		start := time.Now()
		reply, err := executor.Execute(context.Background(), composition.Request{Endpoint: sample.Request})
		elapsed := time.Since(start).Seconds() * 1000
		check(<-done)
		check(err)
		actual, err := json.Marshal(reply.Body)
		check(err)
		wanted := map[string]int{}
		if phase.disconnect {
			for node, call := range sample.Expect.Calls {
				wanted[node] = call.Count
			}
		}
		mu.Lock()
		passed := reply.Status == sample.Expect.Response.Status && bytes.Equal(actual, expected) &&
			reflect.DeepEqual(reply.Headers, sample.Expect.Response.Headers) && reflect.DeepEqual(calls, wanted)
		check(json.NewEncoder(os.Stdout).Encode(map[string]any{
			"phase": phase.name, "redis_gets": 1, "redis_address": listener.Addr().String(),
			"disconnect": phase.disconnect, "elapsed_ms": elapsed, "status": reply.Status,
			"body": reply.Body, "mock_calls": calls, "expected_mock_calls": wanted, "passed": passed,
		}))
		clear(calls)
		mu.Unlock()
		if !passed {
			log.Fatal("cache probe mismatch")
		}
	}
}
