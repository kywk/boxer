package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/boxer/contracts"
	"github.com/boxer/server/kongadmin"
)

type workItem struct {
	deployment
	actor   string
	attempt int
	input   kongadmin.Input
	nodes   []kongadmin.Observation
}

func (s *server) work(ctx context.Context) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.runOne(ctx); err != nil && !errors.Is(err, sql.ErrNoRows) {
				log.Print("deployment worker database error")
			}
		}
	}
}

// Claim and journal before leaving PostgreSQL. Apply re-reads the route and
// plugin before any write, including when resuming an abandoned lease.
func (s *server) claim(ctx context.Context) (workItem, error) {
	var j workItem
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return j, err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `UPDATE deployments SET status='APPLYING', observations='[]',
 lease_until=now()+interval '60 seconds',attempt=attempt+1
 WHERE (workspace,id) IN (
 SELECT workspace,id FROM deployments WHERE status='QUEUED'
 OR (status IN ('APPLYING','CP_ACCEPTED','SYNCING') AND lease_until<now())
 ORDER BY created_at LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING workspace,id,flow,revision,actor,attempt`).Scan(&j.input.Workspace, &j.ID, &j.Flow, &j.Revision, &j.actor, &j.attempt)
	if err != nil {
		return j, err
	}
	if err = audit(tx, j.input.Workspace, j.ID, j.actor, "APPLYING"); err != nil {
		return j, err
	}
	return j, tx.Commit()
}

func (s *server) runOne(ctx context.Context) error {
	j, err := s.claim(ctx)
	if err != nil {
		return err
	}
	in := &j.input
	in.FlowID = j.Flow
	var snapshot []byte
	var allowed bool
	err = s.db.QueryRowContext(ctx, `SELECT r.snapshot,r.plan,r.hash,
 coalesce(f.route_id,''),coalesce(f.plugin_id,''),coalesce(p.hash,''),d.operation='DISABLE',f.disabled_revision IS NOT NULL,
 f.active IS NOT DISTINCT FROM d.previous AND EXISTS(
 SELECT 1 FROM memberships WHERE workspace=d.workspace AND actor=d.actor AND role IN ('Publisher','Admin'))
 FROM deployments d JOIN flows f ON f.workspace=d.workspace AND f.id=d.flow
 JOIN revisions r ON r.workspace=d.workspace AND r.flow=d.flow AND r.revision=d.revision
 LEFT JOIN revisions p ON p.workspace=d.workspace AND p.flow=d.flow AND p.revision=coalesce(d.previous,f.disabled_revision)
 WHERE d.workspace=$1 AND d.id=$2 AND d.attempt=$3 AND d.status='APPLYING'`, in.Workspace, j.ID, j.attempt).Scan(&snapshot, &in.Plan, &in.PlanHash, &in.RouteID, &in.PluginID, &in.PreviousHash, &in.Disable, &in.Restore, &allowed)
	if err != nil {
		return err
	}
	var d draft
	if err = json.Unmarshal(snapshot, &d); err != nil {
		return err
	}
	// Isolation must remain possible even after dependency revocation.
	if allowed && !in.Disable {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		plan, _, err := s.compileCatalog(tx, in.Workspace, j.Flow, j.Revision, d, &j.Revision)
		var issue problem
		if err != nil && !errors.As(err, &issue) {
			return err
		}
		allowed = err == nil && plan == in.Plan && contracts.PlanHash(plan) == in.PlanHash
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if !allowed || j.actor == "local:demo" && !s.dev {
		status := "FAILED"
		if j.attempt > 1 {
			status = "UNKNOWN"
		}
		return s.finish(ctx, j, kongadmin.Result{Status: status})
	}
	in.Method, in.Host, in.Path = d.Trigger.Method, d.Trigger.Host, d.Trigger.Path
	call, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	in.Evidence = &j.nodes
	in.Accepted = func(out kongadmin.Result) error {
		for _, state := range []string{"CP_ACCEPTED", "SYNCING"} {
			if err := s.checkpoint(call, j, out, state); err != nil {
				return err
			}
		}
		return nil
	}
	out, err := s.applyWithAdoption(call, *in)
	if err != nil || out.RouteID == "" || out.PluginID == "" || in.Disable && out.Status != "DISABLED" || !in.Disable && out.Status != "ACTIVE" && out.Status != "PARTIAL" {
		out.Status = "UNKNOWN"
	}
	return s.finish(ctx, j, out)
}

func (s *server) finish(ctx context.Context, j workItem, out kongadmin.Result) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// A revocation racing a deployment must remain visible as an unresolved rollout.
	if out.Status == "ACTIVE" {
		var revoked bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM catalog_dependencies d
 JOIN catalog_grants g ON g.id=d.grant_id
 WHERE d.workspace=$1 AND d.flow=$2 AND d.revision=$3 AND g.status<>'ACTIVE')`,
			j.input.Workspace, j.Flow, j.Revision).Scan(&revoked)
		if err != nil {
			return err
		}
		if revoked {
			out.Status = "UNKNOWN"
		}
	}
	// Fence stale workers after another process has taken the lease.
	evidence, err := json.Marshal(j.nodes)
	if err != nil {
		return err
	}
	if j.nodes == nil {
		evidence = []byte("[]")
	}
	// ACTIVE means a completed operation for the existing pending index and
	// publication queries. The binding and the public outcome are DISABLED.
	terminal := out.Status
	if terminal == "DISABLED" {
		terminal = "ACTIVE"
	}
	var revision int64
	err = tx.QueryRowContext(ctx, `UPDATE deployments SET status=$4,lease_until=NULL,observations=$5
 WHERE workspace=$1 AND id=$2 AND attempt=$3 AND status IN ('APPLYING','CP_ACCEPTED','SYNCING') AND lease_until>clock_timestamp()
 RETURNING revision`, j.input.Workspace, j.ID, j.attempt, terminal, string(evidence)).Scan(&revision)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE flows SET route_id=coalesce(nullif($3,''),route_id),
 plugin_id=coalesce(nullif($4,''),plugin_id),
 disabled_revision=CASE WHEN $5='DISABLED' THEN $6 WHEN $5='ACTIVE' THEN NULL ELSE disabled_revision END,
 active=CASE WHEN $5='ACTIVE' THEN $6 WHEN $5='DISABLED' THEN NULL ELSE active END WHERE workspace=$1 AND id=$2`, j.input.Workspace, j.Flow, out.RouteID, out.PluginID, out.Status, revision)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO deployment_events(workspace,deployment,actor,status,observations) VALUES($1,$2,$3,$4,$5)`, j.input.Workspace, j.ID, j.actor, out.Status, string(evidence)); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *server) checkpoint(ctx context.Context, j workItem, out kongadmin.Result, state string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	previous := "APPLYING"
	if state == "SYNCING" {
		previous = "CP_ACCEPTED"
	}
	var flow string
	err = tx.QueryRowContext(ctx, `UPDATE deployments SET status=$4 WHERE workspace=$1 AND id=$2 AND attempt=$3
 AND status=$5 AND lease_until>clock_timestamp() RETURNING flow`, j.input.Workspace, j.ID, j.attempt, state, previous).Scan(&flow)
	if err != nil {
		return err
	}
	if state == "CP_ACCEPTED" {
		if _, err = tx.ExecContext(ctx, `UPDATE flows SET route_id=$3,plugin_id=$4 WHERE workspace=$1 AND id=$2`, j.input.Workspace, flow, out.RouteID, out.PluginID); err != nil {
			return err
		}
	}
	if err = audit(tx, j.input.Workspace, j.ID, j.actor, state); err != nil {
		return err
	}
	return tx.Commit()
}
