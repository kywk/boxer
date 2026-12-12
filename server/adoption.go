package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
	"github.com/lib/pq"
)

// NULL retains the D2 managed-route lifecycle. Keep the raw Kong IDs under
// their existing workspace uniqueness constraints.
func init() {
	migration += `
 ALTER TABLE flows ADD COLUMN IF NOT EXISTS adoption_fingerprint text;
 ALTER TABLE flows ADD COLUMN IF NOT EXISTS adopted_by text;
 ALTER TABLE flows ADD COLUMN IF NOT EXISTS adopted_at timestamptz;
 `
}

func (s *server) applyWithAdoption(ctx context.Context, in kongadmin.Input) (kongadmin.Result, error) {
	if in.RouteID != "" {
		err := s.db.QueryRowContext(ctx, `SELECT coalesce(adoption_fingerprint,'') FROM flows
 WHERE workspace=$1 AND id=$2 AND route_id=$3 AND coalesce(plugin_id,'')=$4`, in.Workspace, in.FlowID, in.RouteID, in.PluginID).Scan(&in.Fingerprint)
		if err != nil {
			return kongadmin.Result{Status: "UNKNOWN"}, err
		}
	}
	return s.apply(ctx, in)
}

func (s *server) adoptionRoutes(handle func(string, string, func(http.ResponseWriter, request) error)) {
	handle("GET "+base+"/routes", "Viewer", s.inventory)
	handle("GET "+base+"/instances/{pluginId}", "Viewer", s.inventory)
	handle("GET "+base+"/gateway-services", "Viewer", func(w http.ResponseWriter, r request) error {
		services, err := kongadmin.Services(r.Context(), r.workspace)
		if err != nil {
			return err
		}
		return reply(w, 200, services)
	})
	handle("POST "+base+"/adoptions", "Publisher", s.adopt)
}

type routeView struct {
	kongadmin.Endpoint
	RouteID   string `json:"routeId"`
	Flow      string `json:"flowId,omitempty"`
	ReadOnly  bool   `json:"readOnly"`
	Adoptable bool   `json:"adoptable"`
}

// The confirmation covers the current Boxer instance as well as the durable
// route fingerprint. A draft with no corresponding revision proves nothing.
func confirmation(e kongadmin.Endpoint) string {
	if e.Fingerprint == "" {
		return ""
	}
	return contracts.PlanHash(e.Fingerprint + "\x00" + e.PluginID + "\x00" + e.PlanHash)
}

type owner struct {
	flow, route, plugin, hash, fingerprint string
	trigger                                trigger
}

func (s *server) inventory(w http.ResponseWriter, r request) error {
	endpoints, err := kongadmin.Routes(r.Context(), r.workspace)
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT f.id,coalesce(f.route_id,''),coalesce(f.plugin_id,''),
 coalesce(v.hash,''),coalesce(f.adoption_fingerprint,''),coalesce(v.snapshot->'trigger','{}'::jsonb)
 FROM flows f LEFT JOIN revisions v ON (v.workspace,v.flow,v.revision)=(f.workspace,f.id,f.active)
 WHERE f.workspace=$1 AND (f.route_id IS NOT NULL OR f.active IS NOT NULL)`, r.workspace)
	if err != nil {
		return err
	}
	defer rows.Close()
	byFlow := map[string]owner{}
	byRoute := map[string]string{}
	byPlugin := map[string]string{}
	for rows.Next() {
		var o owner
		var raw []byte
		if err = rows.Scan(&o.flow, &o.route, &o.plugin, &o.hash, &o.fingerprint, &raw); err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &o.trigger); err != nil {
			return err
		}
		byFlow[o.flow] = o
		if o.route != "" {
			byRoute[o.route] = o.flow
		}
		if o.plugin != "" {
			byPlugin[o.plugin] = o.flow
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	id := r.PathValue("pluginId")
	views := make([]routeView, 0, len(endpoints))
	for _, e := range endpoints {
		if id != "" && e.PluginID != id {
			continue
		}
		v := routeView{Endpoint: e, RouteID: e.ID, ReadOnly: true}
		if e.Fingerprint != "" {
			o := byFlow[e.FlowID]
			free := byRoute[e.ID] == "" && byPlugin[e.PluginID] == ""
			if e.PluginID == "" {
				v.Adoptable = free
			} else if o.hash == e.PlanHash && o.trigger == (trigger{e.Method, e.Host, e.Path}) && (o.fingerprint == "" || o.fingerprint == e.Fingerprint) {
				if o.route == e.ID && o.plugin == e.PluginID {
					v.Flow, v.ReadOnly = o.flow, false
				} else if free && o.route == "" && o.plugin == "" {
					v.Flow, v.Adoptable = o.flow, true
				}
			}
		}
		v.Fingerprint = ""
		if v.Adoptable {
			v.ReadOnly = false
			v.Fingerprint = confirmation(e)
		}
		if id != "" {
			return reply(w, 200, v)
		}
		views = append(views, v)
	}
	if id != "" {
		return fail(404)
	}
	return reply(w, 200, views)
}

func (s *server) adopt(w http.ResponseWriter, r request) error {
	var b struct {
		FlowID, RouteID, Fingerprint string
		Confirm                      bool
	}
	if err := r.decode(&b); err != nil {
		return err
	}
	if !b.Confirm || !uuid.MatchString(b.FlowID) || b.RouteID == "" || b.Fingerprint == "" {
		return invalid("adoption")
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw []byte
	var activeHash string
	var free bool
	err = tx.QueryRowContext(ctx, `SELECT f.draft,coalesce(v.hash,''),f.route_id IS NULL AND f.plugin_id IS NULL
 AND (f.active IS NULL OR v.snapshot->'trigger'=f.draft->'trigger')
 FROM flows f LEFT JOIN revisions v ON (v.workspace,v.flow,v.revision)=(f.workspace,f.id,f.active)
 WHERE f.workspace=$1 AND f.id=$2 FOR UPDATE OF f`, r.workspace, b.FlowID).Scan(&raw, &activeHash, &free)
	if err != nil {
		return err
	}
	if !free {
		return fail(409)
	}
	var d draft
	if err = json.Unmarshal(raw, &d); err != nil {
		return err
	}
	var pending bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deployments WHERE workspace=$1 AND flow=$2 AND status NOT IN ('ACTIVE','FAILED'))`, r.workspace, b.FlowID).Scan(&pending)
	if err != nil {
		return err
	}
	if pending {
		return fail(409)
	}
	endpoints, err := kongadmin.Routes(ctx, r.workspace)
	if err != nil {
		return err
	}
	for _, e := range endpoints {
		if e.ID != b.RouteID {
			continue
		}
		if confirmation(e) != b.Fingerprint || !d.validEndpoint() || d.Trigger != (trigger{e.Method, e.Host, e.Path}) ||
			e.PlanHash != activeHash || e.PluginID != "" && e.FlowID != b.FlowID {
			return fail(409)
		}
		_, err = tx.ExecContext(ctx, `UPDATE flows SET route_id=$3,plugin_id=nullif($4,''),adoption_fingerprint=$5,
 adopted_by=$6,adopted_at=now() WHERE workspace=$1 AND id=$2`, r.workspace, b.FlowID, e.ID, e.PluginID, e.Fingerprint, r.actor)
		var conflict *pq.Error
		if errors.As(err, &conflict) && conflict.Code == "23505" {
			return fail(409)
		}
		if err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return reply(w, 200, object{"flowId": b.FlowID, "routeId": e.ID, "pluginId": e.PluginID})
	}
	return fail(404)
}
