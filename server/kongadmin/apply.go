// Package kongadmin deploys dedicated, service-less routes. The caller
// serializes deployments and supplies the approved workspace Admin API root.
package kongadmin

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type Input struct {
	Disable, Restore                                bool
	Accepted                                        func(Result) error
	Evidence                                        *[]Observation
	Fingerprint                                     string
	Workspace, FlowID, Method, Host, Path           string
	Plan, PlanHash, RouteID, PluginID, PreviousHash string
}
type Result struct{ RouteID, PluginID, Status string }

var (
	ErrDrift   = errors.New("Kong binding missing, conflicting or changed")
	errInvalid = errors.New("invalid deployment input")
	digest     = regexp.MustCompile("^[a-f0-9]{64}$")
	identifier = regexp.MustCompile("^[a-zA-Z0-9_-]+$")
	hostname   = regexp.MustCompile("^[a-z0-9][a-z0-9.-]*[a-z0-9]$")
	template   = regexp.MustCompile("^(/[a-zA-Z0-9_-]+)*/[{]id[}](/[a-zA-Z0-9_-]+)*$")
)

type config struct {
	Plan string `json:"plan"`
	Hash string `json:"plan_hash"`
}

func (c config) valid(flow string) bool {
	var p struct {
		PlanVersion, Revision int64
		FlowID                string
	}
	return len(c.Plan) <= 65536 && utf8.ValidString(c.Plan) &&
		fmt.Sprintf("%x", sha256.Sum256([]byte(c.Plan))) == c.Hash &&
		json.Unmarshal([]byte(c.Plan), &p) == nil && p.FlowID == flow && p.PlanVersion == 1 && p.Revision > 0
}

type route struct {
	ID            string         `json:"id,omitempty"`
	Name          string         `json:"name"`
	Hosts         []string       `json:"hosts"`
	Methods       []string       `json:"methods"`
	Paths         []string       `json:"paths"`
	Protocols     []string       `json:"protocols"`
	Service       any            `json:"service,omitempty"`
	Headers       map[string]any `json:"headers,omitempty"`
	SNIs          []string       `json:"snis,omitempty"`
	Expression    string         `json:"expression,omitempty"`
	RegexPriority int            `json:"regex_priority,omitempty"`
}
type plugin struct {
	ID, Name          string
	Route             struct{ ID string }
	Service, Consumer any
	ConsumerGroup     any `json:"consumer_group"`
	Enabled           bool
	Protocols         []string
	Config            config
}

func protocols(v []string) bool {
	return len(v) == 2 && slices.Contains(v, "http") && slices.Contains(v, "https")
}

func (in Input) target() route {
	name := fmt.Sprintf("boxer-%x", sha256.Sum256([]byte(in.Workspace+"\x00"+in.FlowID)))
	path := strings.Replace(regexp.QuoteMeta(in.Path), `\{id\}`, "(?<id>[^/]+)", 1)
	return route{Name: name, Hosts: []string{in.Host}, Methods: []string{in.Method}, Paths: []string{"~" + path + "$"}, Protocols: []string{"http", "https"}}
}

// Fail closed on arbitrary PCRE overlap. Literal Kong paths match by prefix.
func (r route) conflicts(in Input) bool {
	if r.Expression != "" {
		return true
	}
	if len(r.Methods) > 0 && !slices.Contains(r.Methods, in.Method) {
		return false
	}
	host := len(r.Hosts) == 0
	for _, h := range r.Hosts {
		h = strings.ToLower(h)
		if h == in.Host || strings.Contains(h, "*") {
			host = true
		}
	}
	if !host {
		return false
	}
	prefix, _, _ := strings.Cut(in.Path, "{id}")
	for _, p := range r.Paths {
		if p == isolated {
			continue
		}
		if strings.HasPrefix(p, "~/") && strings.HasSuffix(p, "$") {
			other := strings.Replace(p[1:len(p)-1], "(?<id>[^/]+)", "{id}", 1)
			if template.MatchString(other) && !overlap(other, in.Path) {
				continue
			}
		}
		if strings.HasPrefix(p, "~") || strings.HasPrefix(prefix, p) || strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return len(r.Paths) == 0
}

func overlap(left, right string) bool {
	a, b := strings.Split(left, "/"), strings.Split(right, "/")
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != "{id}" && b[i] != "{id}" && v != b[i] {
			return false
		}
	}
	return true
}

// A start anchor cannot match after a nonempty literal.
const isolated = "~/boxer-staging^$"

func (a admin) inspect(ctx context.Context, in Input, want route, id string) (route, error) {
	routes, err := list[route](ctx, a, "/routes")
	if err != nil {
		return route{}, err
	}
	var found route
	for _, r := range routes {
		if r.Name != want.Name {
			if r.ID == id && id != "" || r.conflicts(in) {
				return route{}, ErrDrift
			}
			continue
		}
		if found.ID != "" || !identifier.MatchString(r.ID) || id != "" && id != r.ID ||
			r.Service != nil || len(r.Headers) != 0 || len(r.SNIs) != 0 || r.Expression != "" || r.RegexPriority != 0 ||
			!protocols(r.Protocols) || !slices.Equal(r.Hosts, want.Hosts) || !slices.Equal(r.Methods, want.Methods) ||
			len(r.Paths) != 1 || r.Paths[0] != want.Paths[0] && r.Paths[0] != isolated {
			return route{}, ErrDrift
		}
		found = r
	}
	if id != "" && found.ID == "" {
		return route{}, ErrDrift
	}
	return found, nil
}

func (a admin) binding(ctx context.Context, in Input, rid, pid string) (plugin, error) {
	ps, err := list[plugin](ctx, a, "/routes/"+rid+"/plugins")
	if err != nil {
		return plugin{}, err
	}
	var found plugin
	for _, p := range ps {
		if p.Name != "boxer" {
			continue
		}
		if found.ID != "" || pid != "" && p.ID != pid || !p.validBinding(rid, in.FlowID) {
			return plugin{}, ErrDrift
		}
		found = p
	}
	if pid != "" && found.ID == "" {
		return plugin{}, ErrDrift
	}
	return found, nil
}

// Apply reconciles retries by stable route name and exact plan bytes. A rollback
// is another plan revision guarded by the current PreviousHash.
func Apply(ctx context.Context, in Input) (Result, error) {
	out := Result{in.RouteID, in.PluginID, "UNKNOWN"}
	a, err := workspaceAdmin(in.Workspace)
	if err != nil {
		return out, err
	}
	desired := config{in.Plan, in.PlanHash}
	if in.Workspace == "" || in.FlowID == "" || in.Method != "GET" || !hostname.MatchString(in.Host) ||
		!template.MatchString(in.Path) || !desired.valid(in.FlowID) ||
		in.PluginID != "" && in.RouteID == "" || in.PreviousHash != "" && (!digest.MatchString(in.PreviousHash) || in.PluginID == "") {
		return out, errInvalid
	}
	want := in.target()
	var r route
	var p plugin
	adopted := in.Fingerprint != ""
	if adopted {
		if !digest.MatchString(in.Fingerprint) || !identifier.MatchString(in.RouteID) {
			return out, errInvalid
		}
		r = want
		r.ID = in.RouteID
		p, err = a.adopted(ctx, in, in.PluginID)
	} else {
		r, err = a.inspect(ctx, in, want, in.RouteID)
	}
	if err != nil {
		return out, err
	}
	if in.Disable || in.Restore {
		if adopted || in.RouteID == "" || in.PluginID == "" || in.PreviousHash == "" || in.Disable && in.Restore {
			return out, errInvalid
		}
		if in.Disable {
			if in.PlanHash != in.PreviousHash {
				return out, ErrDrift
			}
			return a.disable(ctx, in, r, out)
		}
	}
	if r.ID == "" {
		stage := want
		stage.Paths = []string{isolated}
		var created route
		if err = a.call(ctx, "POST", "/routes", stage, &created); err != nil {
			return out, err
		}
		if !identifier.MatchString(created.ID) {
			return out, errAdmin
		}
		out.RouteID = created.ID
		r, err = a.inspect(ctx, in, want, created.ID)
		if err != nil {
			return out, err
		}
		if r.Paths[0] != isolated {
			return out, ErrDrift
		}
	}
	out.RouteID = r.ID
	staged := r.Paths[0] == isolated
	if staged && in.PreviousHash != "" && !in.Restore {
		return out, ErrDrift
	}
	if !adopted {
		p, err = a.binding(ctx, in, r.ID, in.PluginID)
	}
	if err != nil {
		return out, err
	}
	if p.ID == "" {
		if !staged && !adopted {
			return out, ErrDrift
		}
		// Leave an isolated route on failure so retries can resume without
		// deleting an entity another writer may have changed.
		payload := map[string]any{"name": "boxer", "enabled": true, "protocols": want.Protocols, "config": desired}
		if err = a.call(ctx, "POST", "/routes/"+r.ID+"/plugins", payload, &p); err != nil {
			return out, err
		}
		if !identifier.MatchString(p.ID) {
			return out, errAdmin
		}
	} else if p.Config != desired {
		if in.Restore && !staged {
			return out, ErrDrift
		}
		if p.Config.Hash != in.PreviousHash {
			return out, ErrDrift
		}
		var updated plugin
		if err = a.call(ctx, "PATCH", "/plugins/"+p.ID, map[string]any{"config": desired}, &updated); err != nil {
			return out, err
		}
		if updated.ID != p.ID {
			return out, ErrDrift
		}
	}
	out.PluginID = p.ID
	verify := func(path string) error {
		if adopted {
			saved, err := a.adopted(ctx, in, p.ID)
			if err != nil {
				return err
			}
			if saved.Config != desired {
				return ErrDrift
			}
			return nil
		}
		current, err := a.inspect(ctx, in, want, r.ID)
		if err != nil {
			return err
		}
		if current.Paths[0] != path {
			return ErrDrift
		}
		saved, err := a.binding(ctx, in, r.ID, p.ID)
		if err != nil {
			return err
		}
		if saved.Config != desired {
			return ErrDrift
		}
		return nil
	}
	if err = verify(r.Paths[0]); err != nil {
		return out, err
	}
	if staged {
		var activated route
		if err = a.call(ctx, "PATCH", "/routes/"+r.ID, map[string]any{"paths": want.Paths}, &activated); err != nil {
			return out, err
		}
		if err = verify(want.Paths[0]); err != nil {
			return out, err
		}
	}
	return a.confirm(ctx, in, out)
}
