package main

import (
	"database/sql"
	"errors"
	"net/url"
	"strings"

	"github.com/lib/pq"
)

type binding struct {
	URL, CredentialRef, Provider string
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
		approved[id] = b
	}
	if err = rows.Err(); err != nil {
		return "", nil, err
	}
	if err := rejectAggregates(tx, d.Trigger, approved); err != nil {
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

// Nested HTTP aggregation cannot share a trusted budget yet. Block known
// managed targets, including a self-call while previewing a new endpoint.
func rejectAggregates(tx *sql.Tx, entry trigger, approved map[string]binding) error {
	paths := map[string][]string{}
	var hosts []string
	for _, b := range approved {
		u, err := url.Parse(b.URL)
		if err != nil {
			return invalid("steps.operationRef")
		}
		host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if paths[host] == nil {
			hosts = append(hosts, host)
		}
		paths[host] = append(paths[host], u.Path)
	}
	matches := func(host, path string) bool {
		before, after, ok := strings.Cut(path, "{id}")
		if !ok {
			return false
		}
		for _, p := range paths[host] {
			middle, ok := strings.CutPrefix(p, before)
			if !ok {
				continue
			}
			middle, ok = strings.CutSuffix(middle, after)
			if ok && middle != "" && !strings.Contains(middle, "/") {
				return true
			}
		}
		return false
	}
	if matches(entry.Host, entry.Path) {
		return invalid("steps.aggregate")
	}
	if len(hosts) == 0 {
		return nil
	}
	rows, err := tx.Query(`SELECT r.snapshot #>> '{trigger,host}', r.snapshot #>> '{trigger,path}'
 FROM revisions r JOIN flows f ON (r.workspace,r.flow)=(f.workspace,f.id)
 WHERE r.snapshot #>> '{trigger,host}'=ANY($1)
 AND (r.revision=f.active OR EXISTS(SELECT FROM deployments j WHERE
 (j.workspace,j.flow,j.revision)=(r.workspace,r.flow,r.revision) AND j.status NOT IN ('FAILED','ACTIVE')))`, pq.Array(hosts))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var host, path string
		if err = rows.Scan(&host, &path); err != nil {
			return err
		}
		if matches(host, path) {
			return invalid("steps.aggregate")
		}
	}
	return rows.Err()
}
