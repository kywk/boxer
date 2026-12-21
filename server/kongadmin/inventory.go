package kongadmin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
)

func workspaceAdmin(workspace string) (admin, error) {
	a, err := newAdmin()
	if err != nil {
		return admin{}, err
	}
	raw, configured := os.LookupEnv("BOXER_KONG_WORKSPACES")
	if !configured && workspace == "demo" {
		return a, nil
	}
	var names map[string]string
	if workspace == "" || json.Unmarshal([]byte(raw), &names) != nil || !identifier.MatchString(names[workspace]) {
		return admin{}, errAdmin
	}
	for id, name := range names {
		if id != workspace && name == names[workspace] {
			return admin{}, errAdmin
		}
	}
	a.root += "/" + names[workspace]
	return a, nil
}

type Service struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func Services(ctx context.Context, workspace string) ([]Service, error) {
	a, err := workspaceAdmin(workspace)
	if err != nil {
		return nil, err
	}
	return list[Service](ctx, a, "/services")
}

// Keep untrusted plans, policy configurations and upstream addresses out of API responses.
type Endpoint struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Hosts       []string `json:"hosts"`
	Methods     []string `json:"methods"`
	Paths       []string `json:"paths"`
	HasService  bool     `json:"hasService"`
	Host        string   `json:"host,omitempty"`
	Method      string   `json:"method,omitempty"`
	Path        string   `json:"path,omitempty"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	PluginID    string   `json:"pluginId,omitempty"`
	FlowID      string   `json:"-"`
	config      config
	PlanHash    string `json:"-"`
}

func (r route) endpoint() Endpoint {
	e := Endpoint{ID: r.ID, Name: r.Name, Hosts: r.Hosts, Methods: r.Methods, Paths: r.Paths, HasService: r.Service != nil}
	if !identifier.MatchString(r.ID) || r.Service != nil || len(r.Headers) != 0 || len(r.SNIs) != 0 || r.Expression != "" || r.RegexPriority != 0 ||
		!protocols(r.Protocols) || len(r.Hosts) != 1 || !hostname.MatchString(r.Hosts[0]) || len(r.Methods) != 1 || r.Methods[0] != "GET" || len(r.Paths) != 1 {
		return e
	}
	path := strings.Replace(strings.TrimSuffix(strings.TrimPrefix(r.Paths[0], "~"), "$"), "(?<id>[^/]+)", "{id}", 1)
	if template.MatchString(path) && (Input{Path: path}).target().Paths[0] == r.Paths[0] {
		e.Host, e.Method, e.Path = r.Hosts[0], "GET", path
	}
	return e
}

// Canonicalize the full route and non-Boxer policies, including fields unknown
// to the editor. Boxer plan bytes change independently under PreviousHash.
func ownership(root string, raw json.RawMessage, policies []json.RawMessage) (string, error) {
	parts := []string{root}
	for _, data := range append([]json.RawMessage{raw}, policies...) {
		var fields map[string]any
		d := json.NewDecoder(strings.NewReader(string(data)))
		d.UseNumber()
		if d.Decode(&fields) != nil || fields == nil {
			return "", errAdmin
		}
		b, err := json.Marshal(fields)
		if err != nil {
			return "", errAdmin
		}
		parts = append(parts, string(b))
	}
	sort.Strings(parts[2:])
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "\x00")))), nil
}

func Routes(ctx context.Context, workspace string) ([]Endpoint, error) {
	a, err := workspaceAdmin(workspace)
	if err != nil {
		return nil, err
	}
	return a.inventory(ctx, workspace)
}
func (a admin) inventory(ctx context.Context, workspace string) ([]Endpoint, error) {
	raw, err := list[json.RawMessage](ctx, a, "/routes")
	if err != nil {
		return nil, err
	}
	plugins, err := list[json.RawMessage](ctx, a, "/plugins")
	if err != nil {
		return nil, err
	}
	byRoute := map[string][]json.RawMessage{}
	for _, data := range plugins {
		var p struct{ Route struct{ ID string } }
		if json.Unmarshal(data, &p) != nil {
			return nil, errAdmin
		}
		if p.Route.ID != "" {
			byRoute[p.Route.ID] = append(byRoute[p.Route.ID], data)
		}
	}
	routes := make([]route, len(raw))
	seen := map[string]bool{}
	for i, data := range raw {
		if json.Unmarshal(data, &routes[i]) != nil || !identifier.MatchString(routes[i].ID) || seen[routes[i].ID] {
			return nil, errAdmin
		}
		seen[routes[i].ID] = true
	}
	result := make([]Endpoint, 0, len(raw))
	for i, r := range routes {
		e := r.endpoint()
		policies, boxers, err := splitPlugins(byRoute[r.ID])
		if err != nil {
			return nil, err
		}
		eligible := e.Path != "" && len(boxers) <= 1
		if eligible {
			for _, other := range routes {
				if other.ID != r.ID && other.conflicts(Input{Method: e.Method, Host: e.Host, Path: e.Path}) {
					eligible = false
					break
				}
			}
		}
		if len(boxers) > 1 {
			for _, p := range boxers {
				e.PluginID = p.ID
				result = append(result, e)
			}
			continue
		}
		if len(boxers) == 1 {
			p := boxers[0]
			e.PluginID = p.ID
			var plan struct{ FlowID string }
			if json.Unmarshal([]byte(p.Config.Plan), &plan) == nil && plan.FlowID != "" && p.validBinding(r.ID, plan.FlowID) {
				e.FlowID, e.PlanHash, e.config = plan.FlowID, p.Config.Hash, p.Config
			} else {
				eligible = false
			}
		}
		if strings.HasPrefix(r.Name, "boxer-") && (e.FlowID == "" || r.Name != (Input{Workspace: workspace, FlowID: e.FlowID}).target().Name) {
			eligible = false
		}
		if eligible {
			if e.Fingerprint, err = ownership(a.root, raw[i], policies); err != nil {
				return nil, err
			}
		}
		result = append(result, e)
	}
	return result, nil
}

func splitPlugins(data []json.RawMessage) ([]json.RawMessage, []plugin, error) {
	var policies []json.RawMessage
	var boxers []plugin
	for _, raw := range data {
		var meta struct{ Name string }
		if json.Unmarshal(raw, &meta) != nil || meta.Name == "" {
			return nil, nil, errAdmin
		}
		if meta.Name != "boxer" {
			policies = append(policies, raw)
			continue
		}
		var p plugin
		if json.Unmarshal(raw, &p) != nil || !identifier.MatchString(p.ID) {
			return nil, nil, errAdmin
		}
		boxers = append(boxers, p)
	}
	return policies, boxers, nil
}

func (p plugin) validBinding(rid, flow string) bool {
	return identifier.MatchString(p.ID) && p.Route.ID == rid && p.Service == nil && p.Consumer == nil && p.ConsumerGroup == nil && p.Enabled && protocols(p.Protocols) && p.Config.valid(flow)
}

// Existing routes are already live. Never stage, rename or PATCH them.
func (a admin) adopted(ctx context.Context, in Input, pid string) (plugin, error) {
	endpoints, err := a.inventory(ctx, in.Workspace)
	if err != nil {
		return plugin{}, err
	}
	for _, e := range endpoints {
		if e.ID != in.RouteID {
			continue
		}
		if e.Fingerprint != in.Fingerprint || e.Host != in.Host || e.Method != in.Method || e.Path != in.Path ||
			pid != "" && pid != e.PluginID || e.PluginID != "" && e.FlowID != in.FlowID {
			return plugin{}, ErrDrift
		}
		return plugin{ID: e.PluginID, Config: e.config}, nil
	}
	return plugin{}, ErrDrift
}

// ReadBound fetches only platform-registered IDs from the pinned Admin root.
func ReadBound(ctx context.Context, workspace, root, instance, routeID string) (plugin, routeData map[string]any, err error) {
	a, err := workspaceAdmin(workspace)
	if err != nil || a.root != root {
		return nil, nil, errAdmin
	}
	if err = a.call(ctx, "GET", "/plugins/"+instance, nil, &plugin); err != nil {
		return
	}
	err = a.call(ctx, "GET", "/routes/"+routeID, nil, &routeData)
	return
}

// AtomicCall is restricted to a provisioned platform extension. Plain Kong
// Admin PATCH cannot compare the complete plugin and route atomically.
func AtomicCall(ctx context.Context, workspace, root, deployment string, query url.Values, change, result any) error {
	a, err := workspaceAdmin(workspace)
	if err != nil || a.root != root {
		return errAdmin
	}
	path := "/boxer/atomic/" + deployment
	if change == nil {
		return a.call(ctx, "GET", path+"?"+query.Encode(), nil, result)
	}
	return a.call(ctx, "POST", path, change, result)
}
