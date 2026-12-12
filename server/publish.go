package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/boxer/contracts"
)

type publication struct {
	Draft    *int64          `json:"draftVersion"`
	Source   *int64          `json:"sourceRevision"`
	Expected json.RawMessage `json:"expectedActiveRevision"`
	Hash     string          `json:"planHash"`
	Target   string          `json:"target"`
}
type deployment struct {
	ID       string `json:"deploymentId"`
	Flow     string `json:"flowId"`
	Revision int64  `json:"revision"`
	Status   string `json:"status"`
}

func (d deployment) accepted(w http.ResponseWriter, r request) error {
	w.Header().Set("Location", root+"/"+r.workspace+"/deployments/"+d.ID)
	return reply(w, 202, d)
}

func (s *server) publish(w http.ResponseWriter, r request) error {
	var body publication
	if err := r.decode(&body); err != nil {
		return err
	}
	preview := strings.HasSuffix(r.Pattern, "/validate")
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if !preview && (key == "" || len(key) > 200) {
		return fail(400)
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Serialize candidate numbering, draft reads and idempotency checks per flow.
	var snapshot []byte
	var active sql.NullInt64
	err = tx.QueryRowContext(ctx, "SELECT draft,active FROM flows WHERE workspace=$1 AND id=$2 FOR UPDATE", r.workspace, r.flow).Scan(&snapshot, &active)
	if err != nil {
		return err
	}
	serialized, err := json.Marshal(body)
	if err != nil {
		return err
	}
	fingerprint := contracts.PlanHash(string(serialized))
	job := deployment{Flow: r.flow}
	if !preview {
		var existing string
		err = tx.QueryRowContext(ctx, `SELECT id,revision,status,request_hash FROM deployments
 WHERE workspace=$1 AND flow=$2 AND actor=$3 AND idem=$4`, r.workspace, r.flow, r.actor, key).Scan(&job.ID, &job.Revision, &job.Status, &existing)
		if err == nil {
			if existing != fingerprint {
				return fail(409)
			}
			return job.accepted(w, r)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		var expected *int64
		if json.Unmarshal(body.Expected, &expected) != nil || body.Hash == "" {
			return fail(400)
		}
		if (expected != nil) != active.Valid || expected != nil && *expected != active.Int64 {
			return fail(409)
		}
		var pending bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM deployments WHERE workspace=$1 AND flow=$2 AND status NOT IN ('FAILED','ACTIVE'))`, r.workspace, r.flow).Scan(&pending)
		if err != nil {
			return err
		}
		if pending {
			return fail(409)
		}
	}
	if (body.Draft == nil) == (body.Source == nil) {
		return invalid("draftVersion")
	}
	if body.Target != "" && body.Target != "kong" && body.Target != "gateway" {
		return invalid("target")
	}
	if body.Source != nil {
		err = tx.QueryRowContext(ctx, `SELECT snapshot FROM revisions WHERE workspace=$1 AND flow=$2 AND revision=$3`, r.workspace, r.flow, *body.Source).Scan(&snapshot)
		if err != nil {
			return err
		}
	}
	var d draft
	if err = json.Unmarshal(snapshot, &d); err != nil {
		return err
	}
	if body.Draft != nil && *body.Draft != d.Version {
		return fail(409)
	}
	if active.Valid {
		var same bool
		err = tx.QueryRowContext(ctx, `SELECT snapshot->'trigger'=$4::jsonb->'trigger' FROM revisions WHERE workspace=$1 AND flow=$2 AND revision=$3`, r.workspace, r.flow, active, string(snapshot)).Scan(&same)
		if err != nil {
			return err
		}
		if !same {
			return invalid("trigger")
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT coalesce(max(revision),0)+1 FROM revisions WHERE workspace=$1 AND flow=$2`, r.workspace, r.flow).Scan(&job.Revision)
	if err != nil {
		return err
	}
	plan, bindings, err := s.compileCatalog(tx, r.workspace, r.flow, job.Revision, d, body.Source)
	if err != nil {
		return err
	}
	hash := contracts.PlanHash(plan)
	if preview {
		return reply(w, 200, object{"revision": job.Revision, "planHash": hash, "diagnostics": []object{}, "affectedResources": []any{d.Trigger}})
	}
	if body.Hash != hash {
		return fail(409)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO revisions(workspace,flow,revision,source,snapshot,plan,hash) VALUES ($1,$2,$3,$4,$5,$6,$7)`, r.workspace, r.flow, job.Revision, body.Source, string(snapshot), plan, hash)
	if err != nil {
		return err
	}
	for id, b := range bindings {
		_, err = tx.ExecContext(ctx, `INSERT INTO catalog_dependencies(workspace,flow,revision,operation,provider,grant_id,credential_ref)
 VALUES ($1,$2,$3,$4,$5,$6,$7)`, r.workspace, r.flow, job.Revision, id, b.Provider, b.Grant, b.CredentialRef)
		if err != nil {
			return err
		}
	}
	err = tx.QueryRowContext(ctx, `INSERT INTO deployments(workspace,flow,revision,previous,actor,idem,request_hash)
 VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id,status`, r.workspace, r.flow, job.Revision, active, r.actor, key, fingerprint).Scan(&job.ID, &job.Status)
	if err != nil {
		return err
	}
	if err = audit(tx, r.workspace, job.ID, r.actor, job.Status); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return job.accepted(w, r)
}

func audit(tx *sql.Tx, workspace, id, actor, status string) error {
	_, err := tx.Exec(`INSERT INTO deployment_events(workspace,deployment,actor,status) VALUES ($1,$2,$3,$4)`, workspace, id, actor, status)
	return err
}

func (s *server) progress(w http.ResponseWriter, r request) error {
	job := deployment{ID: r.PathValue("deploymentId")}
	err := s.db.QueryRowContext(r.Context(), `SELECT flow,revision,status FROM deployments WHERE workspace=$1 AND id=$2`, r.workspace, job.ID).Scan(&job.Flow, &job.Revision, &job.Status)
	if err != nil {
		return err
	}
	return reply(w, 200, job)
}

func (s *server) reconcile(w http.ResponseWriter, r request) error {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	job := deployment{ID: r.PathValue("deploymentId")}
	err = tx.QueryRowContext(r.Context(), `SELECT flow,revision,status FROM deployments WHERE workspace=$1 AND id=$2 FOR UPDATE`, r.workspace, job.ID).Scan(&job.Flow, &job.Revision, &job.Status)
	if err != nil {
		return err
	}
	if job.Status != "UNKNOWN" && job.Status != "PARTIAL" {
		return fail(409)
	}
	job.Status = "QUEUED"
	if _, err = tx.ExecContext(r.Context(), `UPDATE deployments SET status='QUEUED' WHERE workspace=$1 AND id=$2`, r.workspace, job.ID); err != nil {
		return err
	}
	if err = audit(tx, r.workspace, job.ID, r.actor, "RECONCILE"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return job.accepted(w, r)
}
