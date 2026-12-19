package gogen

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boxer/contracts/composition"
)

func example[T composition.Flow | composition.Environment | composition.Suite](t *testing.T, name string) *composition.Document[T] {
	t.Helper()
	data, err := os.ReadFile("../../../docs/composition/examples/" + name + ".yaml")
	if err != nil {
		t.Fatal(err)
	}
	d, err := composition.Parse[T](name, data)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestStandalone(t *testing.T) {
	f := example[composition.Flow](t, "composition")
	e := example[composition.Environment](t, "environment")
	c := example[composition.Suite](t, "tests").Spec.Cases[0]
	var originalCalls atomic.Int32
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		originalCalls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer original.Close()
	e.Spec.Services["original-upstream"] = composition.Service{Provider: "url", URL: original.URL}

	customerStarted := make(chan struct{})
	policiesDone := make(chan struct{})
	counts := map[string]*atomic.Int32{}
	for _, n := range f.Spec.Nodes {
		if n.Type != "call" {
			continue
		}
		count := new(atomic.Int32)
		counts[n.ID] = count
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			want := c.Expect.Calls[n.ID]
			if count.Add(1) != 1 || r.Method != want.Method || r.RequestURI != want.Path {
				t.Errorf("unexpected %s: %s %s", n.ID, r.Method, r.RequestURI)
				w.WriteHeader(400)
				return
			}
			// Neither service may finish before both requests arrive.
			waitFor := customerStarted
			if n.ID == "customer" {
				close(customerStarted)
				waitFor = policiesDone
			} else {
				defer close(policiesDone)
			}
			select {
			case <-waitFor:
			case <-time.After(2 * time.Second):
				t.Error("calls did not overlap")
				return
			}
			reply := c.Mocks[n.ID][0]
			time.Sleep(time.Duration(reply.DelayMS) * time.Millisecond)
			w.WriteHeader(reply.Status)
			json.NewEncoder(w).Encode(reply.Body)
		}))
		defer server.Close()
		e.Spec.Services[n.Service] = composition.Service{Provider: "url", URL: server.URL}
	}
	dir := t.TempDir()
	if err := Write(dir, "example.org/customer-api", f, e); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"test", "./..."}, {"build", "-o", "server", "./cmd/server"}} {
		cmd := exec.Command("go", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "server"), "-addr", "127.0.0.1:0")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { cancel(); cmd.Wait() }()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatal("server failed to start")
	}
	resp, err := http.Get("http://" + scanner.Text() + c.Request.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var got any
	if err = json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	want := c.Expect.Response
	if resp.StatusCode != want.Status || resp.Header.Get("Content-Type") != want.Headers["Content-Type"] || !reflect.DeepEqual(got, want.Body) {
		t.Fatalf("unexpected response %d %v %v", resp.StatusCode, resp.Header, got)
	}
	for id, expected := range c.Expect.Calls {
		if int(counts[id].Load()) != expected.Count {
			t.Errorf("%s count %d", id, counts[id].Load())
		}
	}
	if originalCalls.Load() != 0 {
		t.Errorf("original upstream called %d times", originalCalls.Load())
	}
	t.Log(c.Name, resp.StatusCode, resp.Header.Get("Content-Type"), got, "customer", counts["customer"].Load(), "policies", counts["policies"].Load(), "original", originalCalls.Load())
}

func TestRejectUnsupported(t *testing.T) {
	e := example[composition.Environment](t, "environment")
	for name, change := range map[string]func([]composition.Node){
		"post":          func(n []composition.Node) { n[0].Method = "TRACE" },
		"stream":        func(n []composition.Node) { n[2].OutputMode = "stream" },
		"dependency":    func(n []composition.Node) { n[1].After = []string{"missing"} },
		"secret":        func(n []composition.Node) { n[0].Headers = map[string]string{"Authorization": "private"} },
		"unsafe retry":  func(n []composition.Node) { n[0].Method = "POST"; n[0].Retry.MaxAttempts = 2 },
		"ignored field": func(n []composition.Node) { n[2].TimeoutMS = 10 },
		"cache":         func(n []composition.Node) { n[0].Type = "cache" },
		"invalid jq":    func(n []composition.Node) { n[2].JQ = "(" },
	} {
		t.Run(name, func(t *testing.T) {
			f := example[composition.Flow](t, "composition")
			change(f.Spec.Nodes)
			if err := Write(t.TempDir(), "example.org/api", f, e); err == nil {
				t.Fatal("accepted unsupported flow")
			}
		})
	}
}
