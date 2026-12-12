package kongadmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpsIsolation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	in := revision(1)
	if _, err := Apply(ctx, in); err != nil {
		t.Fatal(err)
	}
	in.RouteID, in.PluginID, in.PreviousHash, in.Disable = "r", "p", in.PlanHash, true
	writes := len(f.writes)
	f.plugins[0].Enabled = false
	if _, err := Apply(ctx, in); !errors.Is(err, ErrDrift) || len(f.writes) != writes {
		t.Fatal(err)
	}
	f.plugins[0].Enabled = true
	// No proxy list means no success even after CP isolation.
	out, err := Apply(ctx, in)
	if err != nil || out.Status != "UNKNOWN" || len(f.writes) != writes+1 || !f.plugins[0].Enabled || f.routes[0].Paths[0] != isolated {
		t.Fatal(out, err)
	}
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Kong-Admin-Token") != "" {
			t.Error("admin header")
		}
		if r.URL.Path == "/bad/customers/C001/overview" {
			w.WriteHeader(404)
			return
		}
		w.Header().Set("Server", "kong/3")
		w.WriteHeader(404)
		fmt.Fprint(w, `{"message":"no Route matched with those values"}`)
	}))
	defer proxy.Close()
	var nodes []Observation
	in.Evidence = &nodes
	a, _ := newAdmin()
	if got := a.probeOnce(ctx, in, []string{proxy.URL, proxy.URL + "/bad"}); got != "UNKNOWN" || nodes[1].Status != "UNKNOWN" {
		t.Fatal(got, nodes)
	}
	t.Setenv("BOXER_KONG_PROBES", proxy.URL)
	out, err = Apply(ctx, in)
	if err != nil || out.Status != "DISABLED" || len(f.writes) != writes+1 || nodes[0].Status != "ISOLATED" {
		t.Fatal(out, err, nodes)
	}
	if err = Check(ctx, in); err != nil {
		t.Fatal(err)
	}
	next := revision(2)
	next.RouteID, next.PluginID, next.Restore, next.PreviousHash = "r", "p", true, in.PlanHash
	live := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("X-Boxer-Plan-Hash", next.PlanHash) }))
	defer live.Close()
	t.Setenv("BOXER_KONG_PROBES", live.URL)
	out, err = Apply(ctx, next)
	if err != nil || out.Status != "ACTIVE" || f.routes[0].Paths[0] == isolated || f.plugins[0].Config.Hash != next.PlanHash {
		t.Fatal(out, err)
	}
	if !errors.Is(Check(ctx, in), ErrDrift) {
		t.Fatal("missing drift")
	}
}

func TestOpsFalseIsolation(t *testing.T) {
	in := revision(1)
	in.Disable = true
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "kong/3")
		w.WriteHeader(404)
		if r.URL.Path == "/customers/C001/overview" {
			fmt.Fprint(w, `{"message":"missing resource"}`)
			return
		}
		fmt.Fprint(w, `{"message":"no Route matched with those values"}`)
	}))
	defer proxy.Close()
	a := admin{client: proxy.Client()}
	for _, root := range []string{proxy.URL, proxy.URL + "/prefix"} {
		if a.probeOnce(context.Background(), in, []string{root}) != "UNKNOWN" {
			t.Fatal("false isolation")
		}
	}
}
