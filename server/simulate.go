package main

import (
	"encoding/json"
	"maps"
	"strconv"
	"strings"
)

// The simulator has no client, URLs or credentials. Time is virtual and
// missing fixtures bypass every error handler, including optional fallbacks.
type simulation struct {
	steps   map[string]step
	mocks   map[string][]mockReply
	trace   []object
	elapsed int
}

type variables map[string]json.RawMessage

func (v variables) lookup(ref string) json.RawMessage {
	if !safeRef(ref) {
		return nil
	}
	path := strings.Split(ref[1:], ".")
	raw := v[path[0]]
	for _, key := range path[1:] {
		var obj variables
		if json.Unmarshal(raw, &obj) != nil {
			return nil
		}
		raw = obj[key]
	}
	return raw
}

func (v variables) value(raw json.RawMessage) json.RawMessage {
	var ref string
	if json.Unmarshal(raw, &ref) == nil && strings.HasPrefix(ref, "$") {
		return v.lookup(ref)
	}
	var expr instruction
	if json.Unmarshal(raw, &expr) == nil && expr["count"] != nil {
		var items []json.RawMessage
		if json.Unmarshal(v.lookup(expr.str("count")), &items) != nil || items == nil {
			return nil
		}
		return json.RawMessage(strconv.Itoa(len(items)))
	}
	return raw
}

// Check the entire subset before consuming any fixtures, even on paths
// which a successful run would skip. Only one level of fork is simulated.
func mockable(raw json.RawMessage, parallel bool) bool {
	var ops []instruction
	if json.Unmarshal(raw, &ops) != nil || len(ops) == 0 {
		return false
	}
	for _, i := range ops {
		switch i.str("op") {
		case "call":
			if i["arg"] != nil || i["onError"] != nil && !mockable(i["onError"], parallel) {
				return false
			}
		case "set":
			var expr instruction
			if json.Unmarshal(i["value"], &expr) == nil && expr["eq"] != nil {
				return false
			}
		case "fork":
			var branches []json.RawMessage
			if parallel || json.Unmarshal(i["branches"], &branches) != nil {
				return false
			}
			for _, b := range branches {
				if !mockable(b, true) {
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func simulate(d draft, c testCase) (object, error) {
	s := simulation{steps: map[string]step{}, mocks: maps.Clone(c.Mocks), trace: []object{}}
	var serial []object
	for _, st := range d.Steps {
		s.steps[st.ID] = st
		serial = append(serial, object{"op": "call", "step": st.ID})
	}
	for id := range c.Mocks {
		if _, ok := s.steps[id]; !ok {
			return nil, invalid("mocks." + id)
		}
	}
	if d.Program == nil {
		d.Program, _ = json.Marshal(serial)
	}
	if !mockable(d.Program, false) || d.OnError != nil && !mockable(d.OnError, false) {
		return nil, invalid("program.mock")
	}
	respond := func(raw json.RawMessage) (variables, int, error) {
		vars := variables{}
		if status, err := s.run(raw, vars); status != 0 || err != nil {
			return nil, status, err
		}
		result := variables{}
		for k, ref := range d.Response.Body {
			result[k] = vars.lookup(ref)
			if result[k] == nil {
				return nil, 500, nil
			}
		}
		return result, 0, nil
	}
	body, status, err := respond(d.Program)
	if err == nil && status != 0 && d.OnError != nil {
		body, status, err = respond(d.OnError)
	}
	if err != nil {
		return nil, err
	}
	result := object{"trace": s.trace, "calls": len(s.trace), "elapsedMs": s.elapsed}
	if status == 0 {
		status = d.Response.Status
		result["headers"] = d.Response.Headers
		result["body"] = body
	}
	result["status"] = status
	return result, nil
}

// A nonzero status represents a simulated runtime failure. Errors are
// invalid fixtures or hard limits and cannot trigger a rescue path.
func (s *simulation) run(raw json.RawMessage, v variables) (int, error) {
	var ops []instruction
	if json.Unmarshal(raw, &ops) != nil {
		return 0, invalid("program")
	}
	for _, i := range ops {
		switch i.str("op") {
		case "set":
			value := v.value(i["value"])
			if value == nil {
				return 500, nil
			}
			v[i.str("id")] = value
		case "call":
			id := i.str("step")
			status, err := s.call(s.steps[id], v)
			if err != nil {
				return 0, err
			}
			if status != 0 && i["onError"] != nil {
				local := maps.Clone(v)
				status, err = s.run(i["onError"], local)
				v[id] = local[id]
			}
			if status != 0 || err != nil {
				return status, err
			}
		case "fork":
			var branches []json.RawMessage
			if json.Unmarshal(i["branches"], &branches) != nil {
				return 0, invalid("program")
			}
			start, end, first := s.elapsed, s.elapsed, 0
			merged := maps.Clone(v)
			for _, b := range branches {
				local := maps.Clone(v)
				s.elapsed = start
				status, err := s.run(b, local)
				if err != nil {
					return 0, err
				}
				if first == 0 {
					first = status
				}
				end = max(end, s.elapsed)
				maps.Copy(merged, local)
			}
			s.elapsed = end
			if first != 0 {
				return first, nil
			}
			maps.Copy(v, merged)
		default:
			return 0, invalid("program.mock")
		}
	}
	return 0, nil
}

func (s *simulation) call(st step, v variables) (int, error) {
	timeout, delay := st.TimeoutMs, st.DelayMs
	if timeout == 0 {
		timeout = 3000
	}
	if delay == 0 {
		delay = 100
	}
	status := 502
	for n := 1; n <= max(1, st.MaxAttempts); n++ {
		if n > 1 {
			s.elapsed += delay
		}
		if len(s.trace) >= 30 || s.elapsed >= 10000 {
			return 0, invalid("limits")
		}
		seq := s.mocks[st.ID]
		if len(seq) == 0 {
			return 0, invalid("mocks." + st.ID)
		}
		m := seq[0]
		s.mocks[st.ID] = seq[1:]
		spent := min(timeout, m.DelayMs)
		s.elapsed += spent
		if s.elapsed >= 10000 {
			return 0, invalid("limits.timeoutMs")
		}
		status = 502
		if m.DelayMs >= timeout {
			status = 504
			m.Status = 504
		}
		s.trace = append(s.trace, object{"nodeId": st.ID, "attempt": n, "status": m.Status, "elapsedMs": spent})
		if m.Status >= 200 && m.Status < 300 {
			v[st.ID] = m.Body
			if m.Status == 204 {
				v[st.ID] = json.RawMessage("null")
			}
			return 0, nil
		}
		if m.Status != 502 && m.Status != 503 && m.Status != 504 {
			break
		}
	}
	if st.Optional {
		v[st.ID] = st.Fallback
		if st.Fallback == nil {
			v[st.ID] = json.RawMessage("null")
		}
		s.trace[len(s.trace)-1]["degraded"] = true
		return 0, nil
	}
	return status, nil
}
