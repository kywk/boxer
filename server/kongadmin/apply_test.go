package kongadmin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

func revision(n int) Input {
	plan := fmt.Sprintf(`{"planVersion":1,"flowId":"overview","revision":%d,"steps":[{"id":"customer","method":"GET","url":"http://gateway/customers/{id}"},{"id":"policies","method":"GET","url":"http://gateway/customers/{id}/policies"}],"response":{"status":200,"body":{"version":%d}}}`, n, 1+(n-1)%2)
	return Input{Workspace: "demo", FlowID: "overview", Method: "GET", Host: "api.example.test", Path: "/customers/{id}/overview", Plan: plan, PlanHash: fmt.Sprintf("%x", sha256.Sum256([]byte(plan)))}
}

type fake struct {
	t       *testing.T
	routes  []route
	plugins []plugin
	writes  []string
	reject  bool
}

func setup(t *testing.T) *fake {
	f := &fake{t: t, routes: []route{}, plugins: []plugin{}}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	t.Setenv("BOXER_KONG_ADMIN", s.URL+"/demo/")
	t.Setenv("BOXER_KONG_TOKEN", t.Name())
	t.Setenv("BOXER_KONG_PROBES", "")
	return f
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Kong-Admin-Token") != f.t.Name() {
		f.t.Error("missing credential")
	}
	key := r.Method + " " + r.URL.Path
	if r.Method != "GET" {
		f.writes = append(f.writes, key)
	}
	read := func(v any) {
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			f.t.Error(err)
		}
	}
	send := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			f.t.Error(err)
		}
	}
	switch key {
	case "GET /demo/routes":
		send(map[string]any{"data": f.routes})
	case "POST /demo/routes":
		var x route
		read(&x)
		if x.Service != nil || x.Paths[0] != isolated {
			f.t.Error("unsafe route")
		}
		x.ID = "r"
		f.routes = append(f.routes, x)
		send(x)
	case "GET /demo/routes/r/plugins":
		send(map[string]any{"data": f.plugins})
	case "POST /demo/routes/r/plugins":
		if f.reject {
			http.Error(w, "private detail", 400)
			return
		}
		var p plugin
		read(&p)
		p.ID = "p"
		p.Route.ID = "r"
		f.plugins = append(f.plugins, p)
		send(p)
	case "PATCH /demo/routes/r":
		if len(f.plugins) != 1 || !f.plugins[0].Enabled {
			f.t.Error("early cutover")
		}
		read(&f.routes[0])
		if f.routes[0].Paths[0] != isolated && f.routes[0].Paths[0] != "~/customers/(?<id>[^/]+)/overview$" {
			f.t.Error("capture")
		}
		send(f.routes[0])
	case "PATCH /demo/plugins/p":
		read(&f.plugins[0])
		send(f.plugins[0])
	default:
		f.t.Error(key)
		http.NotFound(w, r)
	}
}

func TestPublishRetryUpdateRollback(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	in := revision(1)
	f.reject = true
	if _, err := Apply(ctx, in); err == nil || strings.Contains(err.Error(), "private detail") || f.routes[0].Paths[0] != isolated {
		t.Fatal("unsafe failure", err)
	}
	f.reject = false
	for _, n := range []int{1, 2, 3} {
		if n > 1 {
			in = revision(n)
			in.RouteID, in.PluginID, in.PreviousHash = "r", "p", revision(n-1).PlanHash
		}
		for range 2 {
			got, err := Apply(ctx, in)
			if err != nil || got != (Result{"r", "p", "UNKNOWN"}) || f.plugins[0].Config.Plan != in.Plan {
				t.Fatal(n, got, err)
			}
		}
	}
	if strings.Join(f.writes, ",") != "POST /demo/routes,POST /demo/routes/r/plugins,POST /demo/routes/r/plugins,PATCH /demo/routes/r,PATCH /demo/plugins/p,PATCH /demo/plugins/p" {
		t.Fatal(f.writes)
	}
}

func TestDrift(t *testing.T) {
	for name, change := range map[string]func(*fake){
		"missing":  func(f *fake) { f.routes = []route{} },
		"service":  func(f *fake) { f.routes[0].Service = "other" },
		"methods":  func(f *fake) { f.routes[0].Methods = append(f.routes[0].Methods, "POST") },
		"foreign":  func(f *fake) { f.plugins[0].Route.ID = "other" },
		"disabled": func(f *fake) { f.plugins[0].Enabled = false },
		"bytes":    func(f *fake) { f.plugins[0].Config.Plan += " " },
		"stale":    func(f *fake) { f.plugins[0].Config = config{revision(3).Plan, revision(3).PlanHash} },
		"conflict": func(f *fake) { f.routes = append(f.routes, route{ID: "other", Paths: []string{"/customers"}}) },
	} {
		t.Run(name, func(t *testing.T) {
			f := setup(t)
			first := revision(1)
			got, err := Apply(context.Background(), first)
			if err != nil {
				t.Fatal(err)
			}
			change(f)
			next := revision(2)
			next.RouteID, next.PluginID, next.PreviousHash = got.RouteID, got.PluginID, first.PlanHash
			if _, err := Apply(context.Background(), next); err != ErrDrift || len(f.writes) != 3 {
				t.Fatal(err, f.writes)
			}
		})
	}
}

func TestNodeEvidence(t *testing.T) {
	setup(t)
	in := revision(1)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != in.Host || r.Header.Get("Kong-Admin-Token") != "" || r.Method != "GET" || !strings.HasSuffix(r.URL.Path, "/customers/C001/overview") {
			t.Error("probe request")
		}
		switch strings.Split(r.URL.Path, "/")[1] {
		case "a", "b":
			w.Header().Set("X-Boxer-Plan-Hash", in.PlanHash)
		case "old":
			w.Header().Set("X-Boxer-Plan-Hash", revision(2).PlanHash)
		case "redirect":
			http.Redirect(w, r, "/a/customers/C001/overview", 302)
		}
	}))
	defer s.Close()
	for roots, want := range map[string]string{"/a,/b": "ACTIVE", "/a,/old": "PARTIAL", "/a,/none": "PARTIAL", "/none": "UNKNOWN", "/redirect": "UNKNOWN"} {
		a, err := newAdmin()
		if err != nil {
			t.Fatal(err)
		}
		nodes := strings.Split(s.URL+strings.ReplaceAll(roots, ",", ","+s.URL), ",")
		if got := a.probeOnce(context.Background(), in, nodes); got != want {
			t.Error(roots, got)
		}
	}
}

func TestKongPaths(t *testing.T) {
	in := revision(1)
	if isolated != "~/boxer-staging^$" {
		t.Fatal(isolated)
	}
	for path, want := range map[string]bool{
		isolated:                            false,
		in.target().Paths[0]:                true,
		"~/customers/(?<id>[^/]+)/details$": false,
		"~/customers/.*":                    true,
	} {
		if got := (route{Paths: []string{path}}).conflicts(in); got != want {
			t.Error(path, got)
		}
	}
}

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeWindow(t *testing.T) {
	in := revision(1)
	for _, tc := range []struct {
		name, roots, want string
		wait              time.Duration
	}{
		{"disabled", "", "UNKNOWN", 0},
		{"sync", "http://node", "ACTIVE", 5 * time.Second},
		{"stale", "http://node", "PARTIAL", 8 * time.Second},
		{"missing", "http://node", "UNKNOWN", 8 * time.Second},
		{"cancel", "http://node", "UNKNOWN", 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("BOXER_KONG_PROBES", tc.roots)
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				calls := 0
				a := admin{client: &http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					h := http.Header{}
					if tc.name == "sync" && time.Since(start) >= 5*time.Second {
						h.Set("X-Boxer-Plan-Hash", in.PlanHash)
					} else if tc.name == "stale" || tc.name == "sync" {
						h.Set("X-Boxer-Plan-Hash", revision(2).PlanHash)
					}
					return &http.Response{StatusCode: 200, Header: h, Body: http.NoBody}, nil
				})}}
				ctx := context.Background()
				if tc.name == "cancel" {
					short, cancel := context.WithTimeout(ctx, 2*time.Second)
					defer cancel()
					ctx = short
				}
				got := a.probe(ctx, in)
				if got != tc.want || time.Since(start) != tc.wait || (calls == 0) != (tc.roots == "") {
					t.Fatal(got, time.Since(start), calls)
				}
			})
		})
	}
}
