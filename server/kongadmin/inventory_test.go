package kongadmin

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdoptedRoute(t *testing.T) {
	ctx := context.Background()
	in := revision(1)
	in.Workspace = "blue"
	r := in.target()
	r.ID, r.Name = "r", "existing"
	f := &fake{t: t, routes: []route{r}}
	policy := "original"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.Method + " " + req.URL.Path {
		case "GET /demo/plugins":
			data := []any{map[string]any{"route": map[string]string{"id": "r"}, "name": "acl", "config": map[string]string{"group": policy}}}
			for _, p := range f.plugins {
				data = append(data, p)
			}
			json.NewEncoder(w).Encode(map[string]any{"data": data})
		case "GET /demo/services":
			w.Write([]byte(`{"data":[{"id":"svc","name":"Example","host":"hidden"}]}`))
		default:
			f.ServeHTTP(w, req)
		}
	}))
	defer srv.Close()
	t.Setenv("BOXER_KONG_ADMIN", srv.URL)
	t.Setenv("BOXER_KONG_TOKEN", t.Name())
	t.Setenv("BOXER_KONG_PROBES", "")
	for _, mapping := range []string{`{}`, `{"blue":"../demo"}`, `{"blue":"demo","red":"demo"}`, `null`} {
		t.Setenv("BOXER_KONG_WORKSPACES", mapping)
		if _, err := Routes(ctx, "blue"); err == nil {
			t.Fatal("unsafe mapping")
		}
	}
	t.Setenv("BOXER_KONG_WORKSPACES", `{"blue":"demo"}`)
	services, err := Services(ctx, "blue")
	if err != nil || len(services) != 1 || services[0].ID != "svc" {
		t.Fatal(services, err)
	}
	list := func() Endpoint {
		t.Helper()
		entries, err := Routes(ctx, "blue")
		if err != nil || len(entries) == 0 {
			t.Fatal(entries, err)
		}
		b, _ := json.Marshal(entries)
		if strings.Contains(string(b), "original") || strings.Contains(string(b), "planVersion") {
			t.Fatal("policy or plan leak")
		}
		return entries[0]
	}
	in.RouteID, in.Fingerprint = r.ID, list().Fingerprint
	if in.Fingerprint == "" {
		t.Fatal("no candidate")
	}
	reject := func() {
		t.Helper()
		n := len(f.writes)
		if _, err := Apply(ctx, in); !errors.Is(err, ErrDrift) || len(f.writes) != n {
			t.Fatal(err, f.writes)
		}
	}
	policy = "changed"
	reject()
	policy = "original"
	f.routes[0].Methods = []string{"POST", "GET"}
	reject()
	f.routes[0] = r
	f.routes[0].Service = "upstream"
	reject()
	f.routes = []route{r, {ID: "other", Paths: []string{"/customers"}}}
	reject()
	f.routes = []route{r}
	f.reject = true
	if _, err = Apply(ctx, in); err == nil {
		t.Fatal("expected Kong rejection")
	}
	f.reject = false
	out, err := Apply(ctx, in)
	if err != nil || out.RouteID != "r" || out.PluginID != "p" || list().PluginID != "p" {
		t.Fatal(out, err)
	}
	in.PluginID, in.PreviousHash = "p", in.PlanHash
	in.Plan, in.PlanHash = revision(2).Plan, revision(2).PlanHash
	if _, err = Apply(ctx, in); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.writes, ",") != "POST /demo/routes/r/plugins,POST /demo/routes/r/plugins,PATCH /demo/plugins/p" {
		t.Fatal(f.writes)
	}
}
