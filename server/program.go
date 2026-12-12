package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/boxer/contracts"
)

func safeKey(k string) bool { return k != "__proto__" && k != "prototype" && k != "constructor" }
func safeID(id string) bool { return stepID.MatchString(id) && safeKey(id) }
func safeRef(ref string) bool {
	if !fieldRef.MatchString(ref) {
		return false
	}
	parts := strings.Split(ref[1:], ".")
	for _, key := range parts {
		if !safeKey(key) || strings.Trim(key, "0123456789") == "" {
			return false
		}
	}
	return len(parts) <= 64
}

type instruction map[string]json.RawMessage

func (i instruction) str(key string) string {
	var s string
	json.Unmarshal(i[key], &s)
	return s
}

// Count all paths, including handlers. The contracts compiler checks exact
// fields, expression types and scope after expansion.
func checkProgram(d draft) error {
	nodes := 0
	var block func(json.RawMessage, int) bool
	block = func(raw json.RawMessage, depth int) bool {
		var list []instruction
		if depth > 5 || json.Unmarshal(raw, &list) != nil || list == nil {
			return false
		}
		nodes += len(list)
		if nodes > 50 {
			return false
		}
		for _, i := range list {
			switch i.str("op") {
			case "call", "set", "if", "switch", "each":
			case "fork":
				if i.str("strategy") != "all" {
					return false
				}
			default:
				return false
			}
			for _, key := range []string{"then", "else", "do", "default", "onError"} {
				if sub, ok := i[key]; ok && !block(sub, depth+1) {
					return false
				}
			}
			if raw, ok := i["branches"]; ok {
				var branches []json.RawMessage
				if json.Unmarshal(raw, &branches) != nil || len(branches) < 2 || len(branches) > 10 {
					return false
				}
				for _, sub := range branches {
					if !block(sub, depth+1) {
						return false
					}
				}
			}
			if raw, ok := i["cases"]; ok {
				var cases map[string]json.RawMessage
				if json.Unmarshal(raw, &cases) != nil {
					return false
				}
				for _, sub := range cases {
					if !block(sub, depth+1) {
						return false
					}
				}
			}
		}
		return true
	}
	if d.Program == nil {
		nodes = len(d.Steps)
	} else if !block(d.Program, 1) || nodes == 0 {
		return invalid("program")
	}
	if d.OnError != nil && !block(d.OnError, 1) {
		return invalid("onError")
	}
	return nil
}

type expansion struct {
	visiting map[string]bool
	count    int
}

// Includes are top-level only. Recompile each immutable snapshot under its
// original grant bindings and require byte equality with the frozen plan.
func (s *server) expand(tx *sql.Tx, ws, flow string, d *draft, x *expansion) error {
	if d.Program == nil {
		return nil
	}
	var list []instruction
	if json.Unmarshal(d.Program, &list) != nil || len(list) == 0 || len(list) > 50 {
		return invalid("program")
	}
	x.visiting[flow] = true
	defer delete(x.visiting, flow)
	var out []any
	changed := false
	for n, i := range list {
		if i.str("op") != "include" {
			out = append(out, i)
			continue
		}
		if !changed && reservedNames(*d) {
			return invalid("program.include")
		}
		changed = true
		child := i.str("flowId")
		var rev int64
		x.count++
		if len(i) != 3 || !uuid.MatchString(child) || json.Unmarshal(i["revision"], &rev) != nil || rev < 1 || x.visiting[child] || len(x.visiting) > 5 || x.count > 50 {
			return invalid("program.include")
		}
		var raw []byte
		var plan, hash string
		err := tx.QueryRow("SELECT snapshot,plan,hash FROM revisions WHERE workspace=$1 AND flow=$2 AND revision=$3", ws, child, rev).Scan(&raw, &plan, &hash)
		if errors.Is(err, sql.ErrNoRows) {
			return invalid("program.include")
		}
		if err != nil {
			return err
		}
		var sub draft
		if json.Unmarshal(raw, &sub) != nil || sub.OnError != nil || contracts.PlanHash(plan) != hash {
			return invalid("program.include")
		}
		if err = s.expand(tx, ws, child, &sub, x); err != nil {
			return err
		}
		rebuilt, _, err := s.compileExpanded(tx, ws, child, rev, sub, &rev)
		if err != nil {
			return err
		}
		if rebuilt != plan || len(d.Steps)+len(sub.Steps) > 30 {
			return invalid("program.include")
		}
		// Inline only sequential calls and reference projections. The child
		// inherits the entry id. Export response fields in deterministic order.
		prefix := fmt.Sprintf("_sub%d_", n)
		for _, st := range sub.Steps {
			st.ID = prefix + st.ID
			d.Steps = append(d.Steps, st)
			if sub.Program == nil {
				out = append(out, object{"op": "call", "step": st.ID})
			}
		}
		var ops []instruction
		if sub.Program != nil && json.Unmarshal(sub.Program, &ops) != nil {
			return invalid("program.include")
		}
		for _, op := range ops {
			switch {
			case op.str("op") == "call" && len(op) == 2:
				out = append(out, object{"op": "call", "step": prefix + op.str("step")})
			case op.str("op") == "set" && len(op) == 3 && safeRef(op.str("value")):
				out = append(out, object{"op": "set", "id": prefix + op.str("id"), "value": "$" + prefix + op.str("value")[1:]})
			default:
				return invalid("program.include")
			}
		}
		for _, key := range slices.Sorted(maps.Keys(sub.Response.Body)) {
			if !safeID(key) {
				return invalid("program.include")
			}
			out = append(out, object{"op": "set", "id": key, "value": "$" + prefix + sub.Response.Body[key][1:]})
		}
		if len(out) > 50 {
			return invalid("program")
		}
	}
	if changed {
		var err error
		d.Program, err = json.Marshal(out)
		return err
	}
	return nil
}

// Inspect decoded strings so JSON escapes cannot bypass namespace isolation.
func reservedNames(d draft) bool {
	raw, err := json.Marshal([]any{d.Program, d.OnError, d.Response.Body})
	if err != nil {
		return true
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	for {
		tok, err := dec.Token()
		if err != nil {
			return err != io.EOF
		}
		if str, ok := tok.(string); ok && strings.HasPrefix(strings.TrimPrefix(str, "$"), "_sub") {
			return true
		}
	}
}
