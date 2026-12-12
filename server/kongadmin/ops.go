package kongadmin

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// Node is the one-based position in the configured isolated proxy list.
type Observation struct {
	Node       int       `json:"node"`
	Status     string    `json:"status"`
	Hash       string    `json:"planHash,omitempty"`
	HTTP       int       `json:"httpStatus,omitempty"`
	ObservedAt time.Time `json:"observedAt,omitzero"`
}

func (n *Observation) record(resp *http.Response, in Input) {
	n.HTTP = resp.StatusCode
	h := resp.Header
	hashes := h.Values("X-Boxer-Plan-Hash")
	if len(hashes) == 1 && digest.MatchString(hashes[0]) && n.HTTP >= 200 && n.HTTP < 300 {
		n.Hash = hashes[0]
		n.Status = "STALE"
		if !in.Disable && n.Hash == in.PlanHash {
			n.Status = "MATCH"
		}
		return
	}
	// Only accept the isolated lab gateway's own unmatched-route response.
	// A backend 404 or a generic error page is insufficient.
	if !in.Disable || n.HTTP != 404 || len(hashes) != 0 || !strings.HasPrefix(h.Get("Server"), "kong/") ||
		len(h.Values("Via")) != 0 || len(h.Values("X-Kong-Upstream-Latency")) != 0 || h.Get("Age") != "" {
		return
	}
	var body struct{ Message string }
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1025))
	if err == nil && len(b) <= 1024 && json.Unmarshal(b, &body) == nil && body.Message == "no Route matched with those values" {
		n.Status = "ISOLATED"
	}
}

func (a admin) confirm(ctx context.Context, in Input, out Result) (Result, error) {
	if in.Accepted != nil {
		if err := in.Accepted(out); err != nil {
			return out, err
		}
	}
	out.Status = a.probe(ctx, in)
	return out, nil
}

// Check compares the current control plane with the last confirmed binding.
// It never changes the route or executes the flow.
func Check(ctx context.Context, in Input) error {
	a, err := workspaceAdmin(in.Workspace)
	if err != nil {
		return err
	}
	return a.check(ctx, in)
}

func (a admin) check(ctx context.Context, in Input) error {
	if !identifier.MatchString(in.RouteID) || !identifier.MatchString(in.PluginID) {
		return ErrDrift
	}
	var p plugin
	var err error
	if in.Fingerprint != "" {
		if in.Disable {
			return ErrDrift
		}
		p, err = a.adopted(ctx, in, in.PluginID)
	} else {
		want := in.target()
		r, e := a.inspect(ctx, in, want, in.RouteID)
		if e != nil {
			return e
		}
		if (r.Paths[0] == isolated) != in.Disable {
			return ErrDrift
		}
		p, err = a.binding(ctx, in, r.ID, in.PluginID)
	}
	if err != nil {
		return err
	}
	if p.Config != (config{in.Plan, in.PlanHash}) {
		return ErrDrift
	}
	return nil
}

func (a admin) disable(ctx context.Context, in Input, r route, out Result) (Result, error) {
	// Keep the plugin enabled even during propagation. Never detach or delete.
	current := in
	current.Disable = r.Paths[0] == isolated
	if err := a.check(ctx, current); err != nil {
		return out, err
	}
	if !current.Disable {
		var updated route
		if err := a.call(ctx, "PATCH", "/routes/"+r.ID, map[string]any{"paths": []string{isolated}}, &updated); err != nil {
			return out, err
		}
		if updated.ID != r.ID {
			return out, ErrDrift
		}
		if err := a.check(ctx, in); err != nil {
			return out, err
		}
	}
	out, err := a.confirm(ctx, in, out)
	if err == nil && out.Status == "DISABLED" {
		if err = a.check(ctx, in); err != nil {
			out.Status = "UNKNOWN"
		}
	}
	return out, err
}
