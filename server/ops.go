package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
)

func (s *server) disable(w http.ResponseWriter, r request) error {
	var b struct {
		Expected int64 `json:"expectedActiveRevision"`
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if r.decode(&b) != nil || b.Expected <= 0 || key == "" || len(key) > 200 || len(r.Header.Values("Idempotency-Key")) != 1 {
		return fail(400)
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var active sql.NullInt64
	var managed bool
	err = tx.QueryRowContext(ctx, `SELECT active,adoption_fingerprint IS NULL AND route_id IS NOT NULL AND plugin_id IS NOT NULL
 FROM flows WHERE workspace=$1 AND id=$2 FOR UPDATE`, r.workspace, r.flow).Scan(&active, &managed)
	if err != nil {
		return err
	}
	j := deployment{Flow: r.flow, Revision: b.Expected}
	hash := contracts.PlanHash("disable:" + strconv.FormatInt(b.Expected, 10))
	var existing string
	err = tx.QueryRowContext(ctx, `SELECT id,status,request_hash FROM deployments WHERE workspace=$1 AND flow=$2 AND actor=$3 AND idem=$4`, r.workspace, r.flow, r.actor, key).Scan(&j.ID, &j.Status, &existing)
	if err == nil {
		if existing != hash {
			return fail(409)
		}
		if j.Status == "ACTIVE" {
			j.Status = "DISABLED"
		}
		return j.accepted(w, r)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if !managed || !active.Valid || active.Int64 != b.Expected {
		return fail(409)
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO deployments(workspace,flow,revision,previous,actor,idem,request_hash,operation)
 VALUES($1,$2,$3,$3,$4,$5,$6,'DISABLE') ON CONFLICT DO NOTHING RETURNING id,status`, r.workspace, r.flow, b.Expected, r.actor, key, hash).Scan(&j.ID, &j.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(409)
	}
	if err != nil {
		return err
	}
	if err = audit(tx, r.workspace, j.ID, r.actor, j.Status); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return j.accepted(w, r)
}

func (s *server) operation(w http.ResponseWriter, r request) error {
	var res struct {
		deployment
		Operation string          `json:"operation"`
		Nodes     json.RawMessage `json:"nodes"`
		Hash      string          `json:"planHash"`
		Attempt   int             `json:"attempt"`
	}
	res.ID = r.PathValue("deploymentId")
	err := s.db.QueryRowContext(r.Context(), `SELECT d.flow,d.revision,d.status,d.operation,d.observations,v.hash,d.attempt
 FROM deployments d JOIN revisions v USING(workspace,flow,revision) WHERE d.workspace=$1 AND d.id=$2`, r.workspace, res.ID).Scan(&res.Flow, &res.Revision, &res.Status, &res.Operation, &res.Nodes, &res.Hash, &res.Attempt)
	if err != nil {
		return err
	}
	if res.Operation == "DISABLE" && res.Status == "ACTIVE" {
		res.Status = "DISABLED"
	}
	return reply(w, 200, res)
}

// Compare only the last confirmed binding. Historical jobs retain their outcome.
func (s *server) binding(w http.ResponseWriter, r request) error {
	in := kongadmin.Input{Workspace: r.workspace, FlowID: r.flow}
	var active, disabled *int64
	var raw []byte
	var pending bool
	err := s.db.QueryRowContext(r.Context(), `SELECT f.active,f.disabled_revision,coalesce(f.route_id,''),coalesce(f.plugin_id,''),
 coalesce(f.adoption_fingerprint,''),v.snapshot,coalesce(v.plan,''),coalesce(v.hash,''),
 EXISTS(SELECT FROM deployments d WHERE d.workspace=f.workspace AND d.flow=f.id AND d.status NOT IN ('ACTIVE','FAILED'))
 FROM flows f LEFT JOIN revisions v ON (v.workspace,v.flow,v.revision)=(f.workspace,f.id,coalesce(f.active,f.disabled_revision))
 WHERE f.workspace=$1 AND f.id=$2`, r.workspace, r.flow).Scan(&active, &disabled, &in.RouteID, &in.PluginID, &in.Fingerprint, &raw, &in.Plan, &in.PlanHash, &pending)
	if err != nil {
		return err
	}
	state, drift := "UNBOUND", "UNKNOWN"
	if pending {
		state = "UNKNOWN"
	} else if raw != nil {
		var d draft
		if err = json.Unmarshal(raw, &d); err != nil {
			return err
		}
		in.Method, in.Host, in.Path = d.Trigger.Method, d.Trigger.Host, d.Trigger.Path
		in.Disable = disabled != nil
		ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
		defer cancel()
		state = "UNKNOWN"
		err = kongadmin.Check(ctx, in)
		if errors.Is(err, kongadmin.ErrDrift) {
			drift = "DRIFTED"
		} else if err == nil {
			drift = "MATCH"
			state = "ACTIVE"
			if in.Disable {
				state = "DISABLED"
			}
		}
	}
	return reply(w, 200, object{"flowId": r.flow, "activeRevision": active, "disabledRevision": disabled, "bindingStatus": state, "controlPlaneDrift": drift})
}

func (s *server) auditEvents(w http.ResponseWriter, r request) error {
	q := r.URL.Query()
	limit := 50
	cursor := int64(0)
	var err error
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 200 {
			return fail(400)
		}
	}
	if q.Has("cursor") {
		cursor, err = strconv.ParseInt(q.Get("cursor"), 10, 64)
		if err != nil || cursor <= 0 {
			return fail(400)
		}
	}
	for _, name := range []string{"from", "to"} {
		if q.Has(name) {
			if _, err = time.Parse(time.RFC3339, q.Get(name)); err != nil {
				return fail(400)
			}
		}
	}
	extra := ""
	events := `deployment_events e JOIN deployments d ON (e.workspace,e.deployment)=(d.workspace,d.id)`
	if strings.HasPrefix(r.Pattern, "GET "+compositionRoot+"/") {
		extra = `,e.reason,e.target AS "targetId",e.instance AS "instanceId",e.route AS "routeId",e.before_hash AS "previousHash",e.after_hash AS "expectedHash",e.actual AS "actualHash"`
		events = `(SELECT event_id, recorded_at, actor, workspace, id AS deployment, flow::text, to_jsonb(revision) AS revision,
 CASE WHEN target='kong' THEN CASE WHEN source IS NULL THEN 'PUBLISH' ELSE 'ROLLBACK' END WHEN source IS NULL THEN 'EXPORT' ELSE 'ROLLBACK_EXPORT' END AS operation,
 status,observations,NULL::text AS reason,target,NULL::uuid AS instance,NULL::uuid AS route,NULL::text AS before_hash,hash AS after_hash,NULL::text AS actual FROM composition_exports
 UNION ALL SELECT a.event_id,a.recorded_at,a.actor,j.workspace,j.id,j.flow,to_jsonb(j.revision),a.operation,a.status,a.observations,a.reason,j.target,j.instance,j.route,
 p.evidence->>'previousHash',p.evidence->>'artifactHash',a.actual FROM managed_events a JOIN managed_jobs j ON j.id=a.deployment JOIN managed_previews p ON p.id=j.preview) e`
	}
	return s.list(w, r, `SELECT e.event_id AS cursor,e.recorded_at AS "recordedAt",e.actor,flow AS "flowId",
 e.deployment AS "deploymentId",revision,operation,e.status,e.observations AS nodes`+extra+`
 FROM `+events+`
 WHERE e.workspace=$1 AND ($2='' OR flow::text=$2) AND ($3='' OR e.actor=$3)
 AND ($4='' OR e.recorded_at>=nullif($4,'')::timestamptz) AND ($5='' OR e.recorded_at<nullif($5,'')::timestamptz)
 AND ($6=0 OR e.event_id<$6) AND ($7='' OR e.deployment::text=$7)
 ORDER BY e.event_id DESC LIMIT $8`, r.workspace, q.Get("flowId"), q.Get("actor"), q.Get("from"), q.Get("to"), cursor, q.Get("deploymentId"), limit)
}
