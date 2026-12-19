package kongadmin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

// Graph uses native Boxer configuration. It cannot supply legacy plan evidence.
type Graph struct {
	Input
	Config, Previous json.RawMessage
	Destination      string
	ExpectedStatus   int
}

func (g Graph) DestinationHash() (string, error) {
	a, err := workspaceAdmin(g.Workspace)
	if err != nil {
		return "", err
	}
	seen := map[string]bool{}
	for _, raw := range strings.Split(os.Getenv("BOXER_KONG_PROBES"), ",") {
		root, err := rootURL(raw)
		if err != nil || root != raw || seen[root] || strings.Contains(strings.SplitN(root, "://", 2)[1], "/") {
			return "", errInvalid
		}
		seen[root] = true
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(a.root+"\x00"+g.Host+"\x00"+os.Getenv("BOXER_KONG_PROBES")))), nil
}

// Kong serializes absent optional record fields as null.
func graphEqual(raw, expected json.RawMessage) bool {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil {
		return false
	}
	clean := func(m map[string]any) {
		for k, v := range m {
			if v == nil {
				delete(m, k)
			}
		}
	}
	clean(fields)
	nodes, _ := fields["nodes"].([]any)
	for _, n := range nodes {
		m, _ := n.(map[string]any)
		clean(m)
	}
	var want map[string]any
	if json.Unmarshal(expected, &want) != nil {
		return false
	}
	a, _ := json.Marshal(fields)
	b, _ := json.Marshal(want)
	return string(a) == string(b)
}

func (g Graph) check(ctx context.Context, a admin) error {
	r, err := a.inspect(ctx, g.Input, g.target(), g.RouteID)
	if err != nil {
		return err
	}
	if g.RouteID == "" {
		if r.ID != "" || g.PluginID != "" || len(g.Previous) != 0 {
			return ErrDrift
		}
		return nil
	}
	if (r.Paths[0] == isolated) != g.Restore || !identifier.MatchString(g.PluginID) {
		return ErrDrift
	}
	if g.Restore && !graphEqual(g.Previous, g.Config) {
		return ErrDrift
	}
	return g.binding(ctx, a, g.Previous)
}

func (g Graph) binding(ctx context.Context, a admin, expected json.RawMessage) error {
	ps, err := list[struct {
		plugin
		Config json.RawMessage
	}](ctx, a, "/routes/"+g.RouteID+"/plugins")
	if err != nil {
		return err
	}
	if len(ps) != 1 {
		return ErrDrift
	}
	p := ps[0]
	if p.ID != g.PluginID || p.Name != "boxer" || p.Route.ID != g.RouteID || p.Service != nil || p.Consumer != nil || p.ConsumerGroup != nil || !p.Enabled || !protocols(p.Protocols) || !graphEqual(p.Config, expected) {
		return ErrDrift
	}
	return nil
}

func (g Graph) Check(ctx context.Context) error {
	dest, err := g.DestinationHash()
	if err != nil || dest != g.Destination || !hostname.MatchString(g.Host) || g.Method != "GET" || !template.MatchString(g.Path) {
		return errInvalid
	}
	a, err := workspaceAdmin(g.Workspace)
	if err != nil {
		return err
	}
	return g.check(ctx, a)
}

func (g Graph) Apply(ctx context.Context) (Result, error) {
	out := Result{g.RouteID, g.PluginID, "UNKNOWN"}
	if err := g.Check(ctx); err != nil {
		out.Status = "FAILED"
		return out, err
	}
	a, err := workspaceAdmin(g.Workspace)
	if err != nil {
		return out, err
	}
	want := g.target()
	first := g.RouteID == ""
	if first {
		g.RouteID, err = g.stageRoute(ctx, a, want)
		out.RouteID = g.RouteID
		if err != nil {
			return out, err
		}
	}
	method, path := "POST", "/routes/"+g.RouteID+"/plugins"
	body := map[string]any{"name": "boxer", "enabled": true, "protocols": want.Protocols, "config": g.Config}
	if !first {
		method, path = "PUT", "/plugins/"+g.PluginID
		body["route"] = map[string]string{"id": g.RouteID}
	}
	var saved plugin
	if !g.Restore {
		if err = a.call(ctx, method, path, body, &saved); err != nil {
			return out, err
		}
		if !identifier.MatchString(saved.ID) || !first && saved.ID != g.PluginID {
			return out, ErrDrift
		}
		g.PluginID = saved.ID
		out.PluginID = saved.ID
	}
	activate := first || g.Restore
	if activate {
		g.Restore = false
		if err = g.activateRoute(ctx, a, want); err != nil {
			return out, err
		}
	}
	previous := g.Previous
	g.Previous = g.Config
	if err = g.check(ctx, a); err != nil {
		return out, err
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	healthy := g.probeNodes(probe, a)
	if err = g.check(ctx, a); err != nil {
		return out, err
	}
	if healthy {
		out.Status = "CP_ACCEPTED"
		return out, nil
	}
	// Compensate only while the exact candidate still owns this route.
	if activate {
		if err = g.isolateRoute(ctx, a, want); err != nil {
			return out, err
		}
		out.Status = "ISOLATED"
	} else {
		body["config"] = previous
		if err = a.call(ctx, method, path, body, &saved); err != nil {
			return out, err
		}
		g.Previous = previous
		if err = g.check(ctx, a); err != nil {
			return out, err
		}
		out.Status = "COMPENSATED"
	}
	return out, nil
}

// Keep the created ID even if subsequent inspection detects drift.
func (g Graph) stageRoute(ctx context.Context, a admin, want route) (string, error) {
	stage := want
	stage.Paths = []string{isolated}
	var created route
	if err := a.call(ctx, "POST", "/routes", stage, &created); err != nil {
		return "", err
	}
	if !identifier.MatchString(created.ID) {
		return "", errAdmin
	}
	g.RouteID = created.ID
	r, e := a.inspect(ctx, g.Input, want, g.RouteID)
	if e != nil || r.Paths[0] != isolated {
		return created.ID, ErrDrift
	}
	ps, e := list[plugin](ctx, a, "/routes/"+created.ID+"/plugins")
	if e != nil || len(ps) != 0 {
		return created.ID, ErrDrift
	}
	return created.ID, nil
}

func (g Graph) activateRoute(ctx context.Context, a admin, want route) error {
	if err := g.binding(ctx, a, g.Config); err != nil {
		return err
	}
	r, e := a.inspect(ctx, g.Input, want, g.RouteID)
	if e != nil || r.Paths[0] != isolated {
		return ErrDrift
	}
	if err := a.call(ctx, "PATCH", "/routes/"+g.RouteID, map[string]any{"paths": want.Paths}, &r); err != nil {
		return err
	}
	return nil
}

func (g Graph) probeNodes(probe context.Context, a admin) bool {
	healthy := true
	for i, root := range strings.Split(os.Getenv("BOXER_KONG_PROBES"), ",") {
		n := Observation{Node: i + 1, ObservedAt: time.Now().UTC(), Status: "UNKNOWN"}
		req, e := http.NewRequestWithContext(probe, "GET", root+strings.Replace(g.Path, "{id}", "C001", 1), nil)
		if e == nil {
			req.Host = g.Host
			req.Header.Set("Cache-Control", "no-store")
			if resp, e := a.client.Do(req); e == nil {
				n.HTTP = resp.StatusCode
				n.Status = "OBSERVED"
				resp.Body.Close()
			}
		}
		if n.HTTP != g.ExpectedStatus {
			healthy = false
		}
		if g.Evidence != nil {
			*g.Evidence = append(*g.Evidence, n)
		}
	}
	return healthy
}

func (g Graph) isolateRoute(ctx context.Context, a admin, want route) error {
	var updated route
	if err := a.call(ctx, "PATCH", "/routes/"+g.RouteID, map[string]any{"paths": []string{isolated}}, &updated); err != nil {
		return err
	}
	r, e := a.inspect(ctx, g.Input, want, g.RouteID)
	if e != nil || r.Paths[0] != isolated {
		return ErrDrift
	}
	return nil
}

func (g Graph) RouteName() string { return g.target().Name }
