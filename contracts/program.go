package contracts

import (
	"encoding/json"
	"maps"
	"strings"
)

type executable struct {
	Plan
	main, rescue block
	fields       map[string]expression
	fallback     []any
}

type block []instruction
type instruction struct {
	op, id            string
	step, concurrency int
	reserved          int
	expr, yield       expression
	branches          []block
	cases             map[string]int
}

type compiler struct {
	plan  *executable
	steps map[string]int
	nodes int
}

func compileProgram(p Plan) (*executable, error) {
	out := &executable{Plan: p, fields: map[string]expression{}, fallback: make([]any, len(p.Steps))}
	c := compiler{plan: out, steps: map[string]int{}}
	var raw any
	if p.Program != nil {
		raw, _ = decode(p.Program)
	}
	var serial []any
	for i, s := range p.Steps {
		if !validName(s.ID) || s.MaxAttempts < 0 || s.MaxAttempts > 3 || s.TimeoutMs < 0 || s.TimeoutMs > 3000 || s.DelayMs < 0 || s.DelayMs > 1000 || s.Fallback != nil && !s.Optional {
			return nil, UnsupportedCapability
		}
		c.steps[s.ID] = i
		if s.Fallback != nil {
			out.fallback[i], _ = decode(s.Fallback)
		}
		serial = append(serial, values{"op": "call", "step": s.ID})
	}
	if p.Program == nil {
		raw = serial
	}
	names := scope{}
	var ok bool
	out.main, ok = c.compileBlock(raw, names, 1)
	if !ok {
		return nil, UnsupportedCapability
	}
	rescue := scope{}
	if p.OnError != nil {
		v, _ := decode(p.OnError)
		out.rescue, ok = c.compileBlock(v, rescue, 1)
		if !ok {
			return nil, UnsupportedCapability
		}
	}
	if out.main.minimumCalls(map[string]int{}) > 30 || out.rescue.minimumCalls(map[string]int{}) > 30 {
		return nil, UnsupportedCapability
	}
	body, _ := decode(p.Response.Body)
	fields, ok := body.(values)
	if !ok {
		fields = values{"": body}
	}
	if len(fields) == 0 || len(fields) > 30 {
		return nil, UnsupportedCapability
	}
	for key, v := range fields {
		ref, ok := referenceExpr(v, names)
		if !ok || !safeKey(key) {
			return nil, UnsupportedCapability
		}
		if out.rescue != nil {
			if _, ok := referenceExpr(v, rescue); !ok {
				return nil, UnsupportedCapability
			}
		}
		out.fields[key] = ref
	}
	return out, nil
}

func shape(m values, required, optional string) bool {
	keys := strings.Fields(required)
	for _, k := range keys {
		if _, ok := m[k]; !ok {
			return false
		}
	}
	n := len(keys)
	for _, k := range strings.Fields(optional) {
		if _, ok := m[k]; ok {
			n++
		}
	}
	return n == len(m)
}

func (c *compiler) compileBlock(raw any, names scope, depth int) (block, bool) {
	list, _ := raw.([]any)
	c.nodes += len(list)
	if len(list) == 0 || c.nodes > 50 || depth > 5 {
		return nil, false
	}
	b := make(block, len(list))
	for i, v := range list {
		m, _ := v.(values)
		inst, ok := c.compileNode(m, names, depth)
		if !ok {
			return nil, false
		}
		b[i] = inst
	}
	return b, true
}

func (c *compiler) compileNode(m values, names scope, depth int) (instruction, bool) {
	op, _ := m["op"].(string)
	id, _ := m["id"].(string)
	n := instruction{op: op, id: id}
	var ok bool
	var output kind
	switch op {
	case "call":
		if !shape(m, "op step", "arg onError") {
			return n, false
		}
		n.id, _ = m["step"].(string)
		n.step, ok = c.steps[n.id]
		if !ok {
			return n, false
		}
		step := c.plan.Steps[n.step]
		if step.NestedFlowID != "" {
			n.reserved = childCalls
		}
		if v, has := m["arg"]; has {
			n.expr, ok = parseExpr(v, names)
			if !ok || !n.expr.accepts(text) || !strings.Contains(step.URL, "{id}") {
				return n, false
			}
			if s, known := n.expr.literal.(string); known {
				if _, valid := encodeID(s); !valid {
					return n, false
				}
			}
		}
		if v, has := m["onError"]; has {
			local := maps.Clone(names)
			sub, valid := c.compileBlock(v, local, depth+1)
			k, found := local[n.id]
			if step.Optional || !valid || !found || k == partial {
				return n, false
			}
			n.branches = []block{sub}
		}
	case "set":
		if !shape(m, "op id value", "") {
			return n, false
		}
		n.expr, ok = parseExpr(m["value"], names)
		if !ok {
			return n, false
		}
		output = n.expr.kind
	case "each":
		if !shape(m, "op id items do yield", "concurrency") {
			return n, false
		}
		n.expr, ok = referenceExpr(m["items"], names)
		if !ok || !n.expr.accepts(array) {
			return n, false
		}
		n.concurrency = 1
		if v, has := m["concurrency"]; has {
			num, ok := v.(json.Number)
			count, err := num.Int64()
			if !ok || err != nil || count < 0 || count > 10 {
				return n, false
			}
			n.concurrency = max(1, int(count))
		}
		local := maps.Clone(names)
		local["item"], local["index"] = unknown, number
		sub, valid := c.compileBlock(m["do"], local, depth+1)
		if !valid {
			return n, false
		}
		n.branches = []block{sub}
		n.yield, ok = parseExpr(m["yield"], local)
		if !ok {
			return n, false
		}
		output = array
	case "if", "switch", "fork":
		var choices []any
		switch op {
		case "if":
			if !shape(m, "op test then else", "") {
				return n, false
			}
			n.expr, ok = parseExpr(m["test"], names)
			if !ok || !n.expr.accepts(boolean) {
				return n, false
			}
			choices = []any{m["then"], m["else"]}
		case "switch":
			if !shape(m, "op value cases default", "") {
				return n, false
			}
			n.expr, ok = parseExpr(m["value"], names)
			cases, _ := m["cases"].(values)
			if !ok || !n.expr.accepts(text) || len(cases) == 0 {
				return n, false
			}
			choices = []any{m["default"]}
			n.cases = map[string]int{}
			for k, v := range cases {
				if !safeKey(k) {
					return n, false
				}
				n.cases[k] = len(choices)
				choices = append(choices, v)
			}
		case "fork":
			choices, _ = m["branches"].([]any)
			if !shape(m, "op branches strategy", "") || m["strategy"] != "all" || len(choices) < 2 || len(choices) > 10 {
				return n, false
			}
		}
		// Siblings see only the input. Exclusive paths export their intersection,
		// but even a conditional write reserves the name against later collisions.
		added := scope{}
		counts := map[string]int{}
		for _, raw := range choices {
			local := maps.Clone(names)
			sub, valid := c.compileBlock(raw, local, depth+1)
			if !valid {
				return n, false
			}
			n.branches = append(n.branches, sub)
			for key, k := range local {
				if _, exists := names[key]; exists {
					continue
				}
				if prev, seen := added[key]; seen {
					if op == "fork" {
						return n, false
					}
					if prev == partial || k == partial {
						k = partial
					} else if prev != k {
						k = unknown
					}
				}
				counts[key]++
				added[key] = k
			}
		}
		for key, k := range added {
			if op != "fork" && counts[key] != len(choices) {
				k = partial
			}
			names[key] = k
		}
		return n, true
	default:
		return n, false
	}
	if _, exists := names[n.id]; exists || !validName(n.id) {
		return n, false
	}
	names[n.id] = output
	return n, true
}

// Count unavoidable dispatches on successful paths. Unknown collection
// lengths and retries are charged at runtime, never reserved speculatively.
func (b block) minimumCalls(lengths map[string]int) int {
	total := 0
	for _, n := range b {
		switch n.op {
		case "call":
			total += 1 + n.reserved
			if len(n.branches) > 0 && n.branches[0].minimumCalls(maps.Clone(lengths)) > 30 {
				return 31
			}
		case "set":
			if list, ok := n.expr.literal.([]any); ok {
				lengths[n.id] = len(list)
			} else if len(n.expr.path) == 1 {
				lengths[n.id] = lengths[n.expr.path[0]]
			}
		case "each":
			count := 0
			if len(n.expr.path) == 1 {
				count = lengths[n.expr.path[0]]
			}
			local := maps.Clone(lengths)
			delete(local, "item")
			delete(local, "index")
			cost := n.branches[0].minimumCalls(local)
			if count > 20 || cost > 30 {
				return 31
			}
			total += count * cost
			lengths[n.id] = count
		case "fork":
			for _, branch := range n.branches {
				total += branch.minimumCalls(lengths)
			}
		case "if", "switch":
			cheapest := 31
			for _, branch := range n.branches {
				cost := branch.minimumCalls(maps.Clone(lengths))
				if cost > 30 {
					return 31
				}
				cheapest = min(cheapest, cost)
			}
			total += cheapest
		}
		if total > 30 {
			return 31
		}
	}
	return total
}
