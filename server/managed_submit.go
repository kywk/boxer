package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

func (s *server) managedJob(w http.ResponseWriter, r request) error {
	var raw json.RawMessage
	err := s.db.QueryRowContext(r.Context(), `SELECT row_to_json(d) FROM (
 SELECT j.id AS "deploymentId",j.flow AS "flowId",j.target AS "targetId",j.instance AS "instanceId",j.route AS "routeId",
 j.revision AS "revisionId",j.previous AS "baseRevision",j.status,j.checking AS "reconciling",
 p.evidence->'input'->>'environmentVersion' AS "environmentVersion",p.evidence->>'artifactHash' AS "expectedHash",
 p.evidence->>'previousHash' AS "previousHash",j.actual AS "actualHash",j.observations AS nodes,
 CASE WHEN j.status IN ('UNKNOWN','PARTIAL','FAILED') THEN jsonb_build_array(jsonb_build_object('code',j.status)) ELSE '[]' END AS issues,
 CASE WHEN j.status IN ('UNKNOWN','PARTIAL') AND NOT j.checking AND m.role IN ('Publisher','Admin') THEN '["reconcile"]'::jsonb ELSE '[]' END AS actions
 FROM managed_jobs j JOIN managed_previews p ON p.id=j.preview JOIN memberships m ON m.workspace=j.workspace AND m.actor=$3
 WHERE j.workspace=$1 AND j.id=$2) d`, r.workspace, r.PathValue("deploymentId"), r.actor).Scan(&raw)
	if err != nil {
		return err
	}
	return reply(w, 200, raw)
}

func (s *server) managedSubmit(w http.ResponseWriter, r request) error {
	if r.actor == "local:demo" {
		return fail(404)
	}
	id := r.PathValue("deploymentId")
	op := "PUBLISH"
	var reason, preview string
	if id != "" {
		op = "RECONCILE"
		var body struct{ Reason string }
		if r.decode(&body) != nil {
			return invalid("reconcile")
		}
		reason = body.Reason
	} else {
		var body struct{ PreviewID, Reason string }
		if r.decode(&body) != nil || body.PreviewID == "" || strings.ContainsRune(body.PreviewID, 0) {
			return invalid("previewId")
		}
		preview, reason = body.PreviewID, body.Reason
	}
	if strings.TrimSpace(reason) == "" || len(reason) > 512 || strings.ContainsAny(reason, "\r\n") || unsafeYAML(reason, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
		return invalid("reason")
	}
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) == 0 {
		return fail(428)
	}
	if len(keys) != 1 || strings.TrimSpace(keys[0]) == "" || len(keys[0]) > 256 {
		return invalid("Idempotency-Key")
	}
	key, hash := digest(keys[0]), digest([]string{id, preview, reason})
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = authorizeComposition(tx, r); err != nil {
		return err
	}
	if id != "" {
		if err = tx.QueryRow("SELECT flow FROM managed_jobs WHERE workspace=$1 AND id=$2", r.workspace, id).Scan(&r.flow); err != nil {
			return err
		}
	}
	// Serialize retries and scope changes before checking the durable exclusion.
	var target string
	if err = tx.QueryRow("SELECT target FROM managed_bindings WHERE workspace=$1 AND flow=$2 FOR UPDATE", r.workspace, r.flow).Scan(&target); err != nil {
		return err
	}
	var old, status, job string
	err = tx.QueryRow(`SELECT request_hash,deployment,j.status FROM managed_requests k JOIN managed_jobs j ON j.id=k.deployment
 WHERE k.workspace=$1 AND k.target=$2 AND k.flow=$3 AND k.operation=$4 AND k.actor=$5 AND key_hash=$6`, r.workspace, target, r.flow, op, r.actor, key).Scan(&old, &job, &status)
	switch {
	case err == nil:
		if old != hash {
			return fail(409)
		}
	case errors.Is(err, sql.ErrNoRows):
		if id == "" {
			job, err = s.enqueueManaged(tx, r, preview)
			status = "QUEUED"
		} else {
			job = id
			err = tx.QueryRow(`UPDATE managed_jobs SET checking=true WHERE id=$1 AND workspace=$2 AND target=$3 AND status IN ('UNKNOWN','PARTIAL') AND NOT checking RETURNING status`, id, r.workspace, target).Scan(&status)
			if errors.Is(err, sql.ErrNoRows) {
				return fail(409)
			}
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO managed_requests(workspace,target,flow,operation,actor,key_hash,request_hash,deployment,reason)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, r.workspace, target, r.flow, op, r.actor, key, hash, job, reason)
		if err != nil {
			return err
		}
		if err = managedEvent(tx, job); err != nil {
			return err
		}
	default:
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	w.Header().Set("Location", compositionRoot+"/"+url.PathEscape(r.workspace)+"/deployments/"+job)
	return reply(w, 202, object{"deploymentId": job, "status": status})
}

func (s *server) enqueueManaged(tx *sql.Tx, r request, preview string) (string, error) {
	blocked, err := managedBlocked(tx, r.workspace, r.flow)
	if err != nil {
		return "", err
	}
	if blocked {
		return "", fail(409)
	}
	if _, err = s.recheckPreview(tx, r, preview); err != nil {
		return "", err
	}
	var raw []byte
	var previous string
	err = tx.QueryRow(`SELECT evidence->'input',evidence->>'baseRevision' FROM managed_previews WHERE id=$1 AND actor=$2`, preview, r.actor).Scan(&raw, &previous)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fail(409)
	}
	if err != nil {
		return "", err
	}
	var v validationInput
	if err = json.Unmarshal(raw, &v); err != nil {
		return "", err
	}
	source, err := v.source(tx, r, registration{current: previous})
	if err != nil {
		return "", err
	}
	revision := rand.Text()
	if _, err = tx.Exec("INSERT INTO managed_revisions(workspace,flow,revision,source_yaml,actor) VALUES($1,$2,$3,$4,$5)", r.workspace, r.flow, revision, source, r.actor); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(`INSERT INTO managed_jobs(workspace,flow,target,instance,route,admin_root,expected_nodes,preview,revision,previous,actor,status)
 SELECT workspace,flow,target,instance,route,admin_root,expected_nodes,$3,$4,current_revision,$5,'QUEUED'
 FROM managed_bindings JOIN managed_targets USING(workspace,target) WHERE workspace=$1 AND flow=$2 RETURNING id`, r.workspace, r.flow, preview, revision, r.actor).Scan(&id)
	return id, err
}

func managedEvent(tx *sql.Tx, id string) error {
	_, err := tx.Exec(`INSERT INTO managed_events(deployment,actor,operation,reason,status,actual,observations)
 SELECT j.id,k.actor,k.operation,k.reason,j.status,j.actual,j.observations FROM managed_jobs j
 JOIN managed_requests k ON k.deployment=j.id WHERE j.id=$1 ORDER BY k.request_id DESC LIMIT 1`, id)
	return err
}

func managedBlocked(tx *sql.Tx, workspace, flow string) (bool, error) {
	var blocked bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT FROM managed_bindings b JOIN managed_jobs j USING(workspace,target)
 WHERE b.workspace=$1 AND b.flow=$2 AND (j.instance=b.instance OR j.route=b.route OR j.flow=b.flow)
 AND j.status NOT IN ('ACTIVE','FAILED'))`, workspace, flow).Scan(&blocked)
	return blocked, err
}
