package main

import (
	"database/sql"
	"errors"
	"os"

	"github.com/lib/pq"
)

type binding struct {
	URL, CredentialRef, Provider string
	Gateway                      bool
	NestedFlowID                 string
	Grant                        sql.NullString
}

// Re-resolve on every preview, publication and worker attempt. Lock grants
// through the current verification transaction. Recheck on deployment completion.
func (s *server) compileCatalog(tx *sql.Tx, workspace, flow string, rev int64, d draft, previous *int64) (string, map[string]binding, error) {
	if err := s.expand(tx, workspace, flow, &d, &expansion{visiting: map[string]bool{}}); err != nil {
		return "", nil, err
	}
	return s.compileExpanded(tx, workspace, flow, rev, d, previous)
}

func (s *server) compileExpanded(tx *sql.Tx, workspace, flow string, rev int64, d draft, previous *int64) (string, map[string]binding, error) {
	if len(d.Steps) == 0 && d.Program == nil || len(d.Steps) > 30 {
		return "", nil, invalid("steps")
	}
	refs := make([]string, len(d.Steps))
	for i, st := range d.Steps {
		if !catalogID.MatchString(st.Ref) {
			return "", nil, invalid("steps.operationRef")
		}
		refs[i] = st.Ref
	}
	rows, err := tx.Query(`SELECT id,path,mode,root,credential_ref,provider,grant_id FROM catalog_visible
 WHERE consumer=$1 AND id=ANY($2) ORDER BY id`, workspace, pq.Array(refs))
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()
	approved := map[string]binding{}
	for rows.Next() {
		var id, path, mode, root string
		var b binding
		if err = rows.Scan(&id, &path, &mode, &root, &b.CredentialRef, &b.Provider, &b.Grant); err != nil {
			return "", nil, err
		}
		if _, exists := approved[id]; exists || !(operation{id, "GET", path}).valid() {
			return "", nil, invalid("steps.operationRef")
		}
		target, err := s.destination(mode, root, b.CredentialRef)
		if err != nil {
			return "", nil, err
		}
		b.URL = target + path
		b.Gateway = mode == "gateway"
		approved[id] = b
	}
	if err = rows.Err(); err != nil {
		return "", nil, err
	}
	if os.Getenv("BOXER_NESTING_ENABLED") == "1" {
		err = resolveAggregates(tx, workspace, flow, d.Trigger, approved)
	} else {
		err = rejectAggregates(tx, d.Trigger, approved)
	}
	if err != nil {
		return "", nil, err
	}
	for id, b := range approved {
		if b.Grant.Valid {
			var active bool
			err = tx.QueryRow("SELECT true FROM catalog_grants WHERE id=$1 AND status='ACTIVE' FOR SHARE", b.Grant).Scan(&active)
			if errors.Is(err, sql.ErrNoRows) {
				return "", nil, invalid("steps.operationRef")
			}
			if err != nil {
				return "", nil, err
			}
		}
		// A local operation with the same name must not replace a revoked share.
		if previous != nil {
			var mismatch bool
			err = tx.QueryRow(`SELECT EXISTS(SELECT FROM catalog_dependencies WHERE workspace=$1 AND flow=$2 AND revision=$3 AND operation=$4
    AND (provider<>$5 OR grant_id IS DISTINCT FROM $6))`, workspace, flow, *previous, id, b.Provider, b.Grant).Scan(&mismatch)
			if err != nil {
				return "", nil, err
			}
			if mismatch {
				return "", nil, invalid("steps.operationRef")
			}
		}
	}
	plan, err := d.buildPlan(flow, rev, approved)
	return plan, approved, err
}
