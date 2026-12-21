package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/boxer/server/kongadmin"
)

func validInventory(nodes []string) bool {
	seen := map[string]bool{}
	for _, id := range nodes {
		if strings.TrimSpace(id) == "" || seen[id] {
			return false
		}
		seen[id] = true
	}
	return len(seen) > 0
}

// Only the plugin config and its server-maintained timestamp may change.
func frozenBinding(plugin, route object) string {
	fields := object{}
	for key, v := range plugin {
		if key != "config" && key != "updated_at" {
			fields[key] = v
		}
	}
	return digest([]any{fields, route})
}

type managedWork struct {
	id, workspace, flow, actor, preview, root, instance, route, status string
	expected, previous, remote, binding                                string
	nodes                                                              []string
	expires                                                            time.Time
	checking                                                           bool
}

func (s *server) managedLoop(ctx context.Context) {
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if err := s.managedStep(ctx, ""); err != nil && !errors.Is(err, sql.ErrNoRows) {
				log.Print("managed deployment worker error")
			}
		}
	}
}

// Only the caller that committed QUEUED -> APPLYING may attempt a write.
// Other workers skip the held row or quarantine an abandoned APPLYING row.
// A race between transactions can quarantine early but cannot replay a write.
func (s *server) managedStep(ctx context.Context, claim string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var j managedWork
	var nodes []byte
	err = tx.QueryRow(`SELECT j.id,j.workspace,j.flow,j.actor,j.preview,j.admin_root,j.instance,j.route,j.status,
 p.evidence->>'artifactHash',p.evidence->>'previousHash',p.evidence->>'remoteHash',p.evidence->>'bindingHash',
 j.expected_nodes,p.expires_at,j.checking
 FROM managed_jobs j JOIN managed_previews p ON p.id=j.preview
 WHERE ($1='' AND (j.checking OR j.status IN ('QUEUED','APPLYING','CP_ACCEPTED','SYNCING')))
 OR (j.id::text=$1 AND j.status='APPLYING')
 ORDER BY j.status='QUEUED',j.created_at LIMIT 1 FOR UPDATE OF j SKIP LOCKED`, claim).Scan(&j.id, &j.workspace, &j.flow, &j.actor, &j.preview, &j.root, &j.instance, &j.route, &j.status, &j.expected, &j.previous, &j.remote, &j.binding, &nodes, &j.expires, &j.checking)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(nodes, &j.nodes); err != nil {
		return err
	}
	var status, actual string
	observations := []object{}
	switch j.status {
	case "QUEUED":
		status = "APPLYING"
	case "APPLYING":
		status = "UNKNOWN"
		if claim == j.id {
			status = s.applyManaged(ctx, tx, j)
		}
	case "CP_ACCEPTED":
		status = "SYNCING"
	default:
		// A queued manual verification runs under the requesting publisher.
		if j.checking {
			var allowed bool
			err = tx.QueryRow(`SELECT true FROM memberships WHERE workspace=$1 AND actor=(
 SELECT actor FROM managed_requests WHERE deployment=$2 ORDER BY request_id DESC LIMIT 1)
 AND role IN ('Publisher','Admin') FOR SHARE`, j.workspace, j.id).Scan(&allowed)
			if errors.Is(err, sql.ErrNoRows) {
				status = j.status
				break
			}
			if err != nil {
				return err
			}
		}
		status, actual, observations = j.observe(ctx)
	}
	if status == "ACTIVE" || (j.checking && status == "FAILED") {
		var matches bool
		err = tx.QueryRow(`SELECT true FROM managed_bindings b JOIN managed_targets t USING(workspace,target)
 JOIN managed_jobs j USING(workspace,target,flow)
 WHERE j.id=$1 AND b.current_revision=j.previous AND j.instance=b.instance AND j.route=b.route AND t.admin_root=j.admin_root AND t.expected_nodes=j.expected_nodes FOR UPDATE OF b,t`, j.id).Scan(&matches)
		if errors.Is(err, sql.ErrNoRows) {
			status = "UNKNOWN"
		} else if err != nil {
			return err
		}
		if status == "ACTIVE" {
			if _, err = tx.Exec(`UPDATE managed_bindings b SET current_revision=j.revision FROM managed_jobs j WHERE j.id=$1 AND b.workspace=j.workspace AND b.flow=j.flow`, j.id); err != nil {
				return err
			}
		}
	}
	raw, err := json.Marshal(observations)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE managed_jobs SET status=$2,checking=false,actual=$3,observations=$4 WHERE id=$1", j.id, status, actual, raw); err != nil {
		return err
	}
	if err = managedEvent(tx, j.id); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	switch status {
	case "APPLYING":
		return s.managedStep(ctx, j.id)
	case "UNKNOWN", "PARTIAL":
		log.Printf("managed deployment %s frozen: %s", j.id, status)
	}
	return nil
}

func (s *server) applyManaged(ctx context.Context, tx *sql.Tx, j managedWork) string {
	r := request{(&http.Request{}).WithContext(ctx), j.actor, j.workspace, j.flow}
	config, err := s.recheckPreview(tx, r, j.preview)
	if err != nil {
		// No remote operation attempted.
		return "FAILED"
	}
	change := object{"instanceId": j.instance, "routeId": j.route, "remoteHash": j.remote, "expiresAt": j.expires, "config": config}
	var result struct{ DeploymentID, Status string }
	if kongadmin.AtomicCall(ctx, j.workspace, j.root, j.id, nil, change, &result) != nil || result.DeploymentID != j.id {
		return "UNKNOWN"
	}
	switch result.Status {
	case "ACCEPTED":
		return "CP_ACCEPTED"
	case "REJECTED_UNCHANGED":
		return "FAILED"
	}
	return "UNKNOWN"
}

type nodeProof struct {
	NodeID, ArtifactHash string
	ObservedAt           time.Time
	BehaviorVerified     bool
}

func (j managedWork) observe(ctx context.Context) (string, string, []object) {
	empty := []object{}
	start := time.Now().UTC()
	nonce := rand.Text()
	var proof struct {
		Nonce, DeploymentID, InstanceID, RouteID string
		Sealed                                   bool
		Nodes                                    []nodeProof
	}
	query := url.Values{"nonce": {nonce}, "instanceId": {j.instance}, "routeId": {j.route}, "expiresAt": {j.expires.UTC().Format(time.RFC3339Nano)}}
	if kongadmin.AtomicCall(ctx, j.workspace, j.root, j.id, query, nil, &proof) != nil || proof.Nonce != nonce || proof.DeploymentID != j.id || proof.InstanceID != j.instance || proof.RouteID != j.route || !proof.Sealed {
		return "UNKNOWN", "", empty
	}
	end := time.Now().UTC()
	plugin, route, err := kongadmin.ReadBound(ctx, j.workspace, j.root, j.instance, j.route)
	config, ok := plugin["config"].(object)
	if err != nil || !ok || frozenBinding(plugin, route) != j.binding {
		return "UNKNOWN", "", empty
	}
	normalizeOptional(config)
	actual := digest(config)
	status, nodes := j.evaluate(start, end, actual, proof.Nodes)
	return status, actual, nodes
}

func (j managedWork) evaluate(start, end time.Time, actual string, nodes []nodeProof) (string, []object) {
	out := []object{}
	known := map[string]bool{}
	for _, id := range j.nodes {
		known[id] = true
	}
	if !validInventory(j.nodes) || len(nodes) != len(j.nodes) {
		return "UNKNOWN", out
	}
	current, old := 0, 0
	for _, n := range nodes {
		if !known[n.NodeID] || !n.BehaviorVerified || n.ObservedAt.Before(start) || n.ObservedAt.After(end) {
			return "UNKNOWN", out
		}
		delete(known, n.NodeID)
		switch n.ArtifactHash {
		case j.expected:
			current++
		case j.previous:
			old++
		default:
			return "UNKNOWN", out
		}
		out = append(out, object{"nodeId": n.NodeID, "observedAt": n.ObservedAt, "expectedHash": j.expected, "actualHash": n.ArtifactHash, "behaviorVerified": true})
	}
	switch {
	case actual == j.expected && current == len(nodes):
		return "ACTIVE", out
	case j.checking && actual == j.previous && old == len(nodes):
		return "FAILED", out
	case current > 0 && old > 0:
		return "PARTIAL", out
	}
	return "UNKNOWN", out
}
