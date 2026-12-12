package main

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/lib/pq"
)

type aggregateRevision struct {
	workspace, flow string
	entry           trigger
	active          bool
	steps           []planStep
}

func rejectAggregates(tx *sql.Tx, entry trigger, approved map[string]binding) error {
	// An empty caller identity never authorizes a managed endpoint.
	return resolveAggregates(tx, "", "", entry, approved)
}

func resolveAggregates(tx *sql.Tx, workspace, flow string, entry trigger, approved map[string]binding) error {
	var hosts []string
	for _, b := range approved {
		u, err := url.Parse(b.URL)
		if err != nil || overlaps(entry, u) {
			return invalid("steps.aggregate")
		}
		hosts = append(hosts, canonicalHost(u))
	}
	if len(hosts) == 0 && workspace == "" {
		return nil
	}

	// Serialize graph reads through publication of the pending revision. Take
	// the snapshot in a separate statement after the lock under READ COMMITTED.
	if _, err := tx.Exec("SELECT pg_advisory_xact_lock(20261213,19)"); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT r.workspace,r.flow,r.snapshot->'trigger',COALESCE(r.revision=f.active,false),
 CASE WHEN r.workspace=$1 OR strpos(lower(r.plan),$3)>0 THEN r.plan::jsonb->'steps' ELSE '[]'::jsonb END
 FROM revisions r JOIN flows f ON (r.workspace,r.flow)=(f.workspace,f.id)
 WHERE (r.workspace=$1 OR r.snapshot #>> '{trigger,host}'=ANY($2) OR strpos(lower(r.plan),$3)>0)
 AND (r.revision=f.active OR EXISTS(SELECT FROM deployments j WHERE
 (j.workspace,j.flow,j.revision)=(r.workspace,r.flow,r.revision) AND j.status NOT IN ('FAILED','ACTIVE')))`, workspace, pq.Array(hosts), entry.Host)
	if err != nil {
		return err
	}
	defer rows.Close()
	var revisions []aggregateRevision
	for rows.Next() {
		var r aggregateRevision
		var raw, steps []byte
		if err = rows.Scan(&r.workspace, &r.flow, &raw, &r.active, &steps); err != nil {
			return err
		}
		if json.Unmarshal(raw, &r.entry) != nil || json.Unmarshal(steps, &r.steps) != nil {
			return invalid("steps.aggregate")
		}
		revisions = append(revisions, r)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	return bindAggregates(workspace, flow, entry, approved, revisions)
}

func canonicalHost(u *url.URL) string {
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

// A template with its wildcard in another segment can intersect a managed
// route for some inputs. Such partial matches cannot safely carry a budget.
func overlaps(entry trigger, u *url.URL) bool {
	if canonicalHost(u) != entry.Host {
		return false
	}
	a, b := strings.Split(entry.Path, "/"), strings.Split(u.Path, "/")
	if len(a) != len(b) {
		return false
	}
	for i, v := range a {
		if v != b[i] && v != "{id}" && b[i] != "{id}" {
			return false
		}
	}
	return true
}

type edges map[string][]string

func bindAggregates(workspace, flow string, entry trigger, approved map[string]binding, revisions []aggregateRevision) error {
	denied := invalid("steps.aggregate")
	forward, reverse := edges{}, edges{}
	link := func(from, to string) {
		forward[from] = append(forward[from], to)
		reverse[to] = append(reverse[to], from)
	}
	// Frozen plans include expanded subflows. Never turn a previously ordinary
	// request into a nested call by publishing a route beneath it.
	for _, r := range revisions {
		for _, st := range r.steps {
			u, err := url.Parse(st.URL)
			if err != nil {
				return denied
			}
			if overlaps(entry, u) && (workspace == "" || r.workspace != workspace || st.NestedFlowID != flow) {
				return denied
			}
			if r.workspace == workspace && st.NestedFlowID != "" {
				link(r.flow, st.NestedFlowID)
			}
		}
	}
	for id, b := range approved {
		u, err := url.Parse(b.URL)
		if err != nil {
			return denied
		}
		var target string
		active := false
		for _, r := range revisions {
			if !overlaps(r.entry, u) {
				continue
			}
			if workspace == "" || !uuid.MatchString(flow) || !b.Gateway || b.Provider != workspace || r.workspace != workspace ||
				!uuid.MatchString(r.flow) || r.flow == flow || r.entry.Method != "GET" ||
				(target != "" && target != r.flow) ||
				(strings.Contains(u.Path, "{id}") && u.Path != r.entry.Path) ||
				!(u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1") {
				return denied
			}
			target = r.flow
			active = active || r.active
		}
		if target != "" {
			if !active {
				return denied
			}
			b.NestedFlowID = target
			approved[id] = b
			link(flow, target)
		}
	}
	// Check both directions: replacing a middle flow can extend an existing
	// caller chain. Any cycle reachable in either direction exceeds the bound.
	if reverse.height(flow, 3)+forward.height(flow, 3) > 4 {
		return denied
	}
	return nil
}

func (g edges) height(flow string, remaining int) int {
	if remaining == 0 {
		return 1
	}
	h := 1
	for _, next := range g[flow] {
		h = max(h, 1+g.height(next, remaining-1))
		if h > remaining {
			break
		}
	}
	return h
}
