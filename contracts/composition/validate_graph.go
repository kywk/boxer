package composition

import (
	"maps"
	"slices"
	"strings"
)

func (v *validator) validateGraph(p *plan) error {
	nodes, ids := v.flow.Spec.Nodes, v.ids
	proxy := v.flow.Spec.Mode == "proxy"
	requestIndex := v.requestIndex
	consumers := make(map[string]int)
	state := make([]int, len(nodes))
	var visit func(int) error
	visit = func(i int) error {
		state[i] = 1
		edge := func(field, ref string, control bool) error {
			id, part, has := strings.Cut(ref, ".")
			if !control && ref == "request.body" {
				return nil
			}
			if proxy && !control && ref == "service_response.body" {
				if requestIndex < 0 {
					return nil
				}
				id = nodes[requestIndex].ID
				has = false
			} else if j, ok := ids[id]; ok && nodes[j].Type == "service_request" {
				return v.fail(i, field, "invalid service_request reference")
			}
			if id == "request" && !control && strings.HasPrefix(part, "path.") && v.params[strings.TrimPrefix(part, "path.")] {
				return nil
			}
			consumers[id]++
			j, exists := ids[id]
			if !exists {
				return v.fail(i, field, "unknown reference "+ref)
			}
			if state[j] == 1 {
				return v.fail(i, field, "dependency cycle via "+id)
			}
			if state[j] == 0 {
				if err := visit(j); err != nil {
					return err
				}
			}
			callField := nodes[j].Type == "call" && slices.Contains([]string{"body", "status", "headers", "durationMs", "error", "skipped"}, part)
			cacheField := nodes[j].Type == "cache" && slices.Contains([]string{"hit", "value", "error"}, part)
			if nodes[j].Type == "response" || has && (control || !callField && !cacheField) {
				return v.fail(i, field, "invalid reference "+ref)
			}
			return nil
		}
		for _, key := range slices.Sorted(maps.Keys(nodes[i].Inputs)) {
			ref := nodes[i].Inputs[key]
			if err := edge("inputs."+key, ref, false); err != nil {
				return err
			}
		}
		n := nodes[i]
		for _, ref := range n.Branches {
			if err := edge("branches", ref, false); err != nil {
				return err
			}
		}
		for _, key := range slices.Sorted(maps.Keys(n.Cases)) {
			if err := edge("cases."+key, n.Cases[key], false); err != nil {
				return err
			}
		}
		for _, target := range []struct{ field, ref string }{{"then", n.Then}, {"else", n.Else}, {"fallback", n.Fallback}} {
			if target.ref != "" {
				if err := edge(target.field, target.ref, false); err != nil {
					return err
				}
			}
		}
		for _, ref := range nodes[i].After {
			if err := edge("after", ref, true); err != nil {
				return err
			}
		}
		p.order = append(p.order, nodes[i])
		state[i] = 2
		return nil
	}
	// Only response and required effects (including their dependencies) run.
	for i, n := range nodes {
		if n.RequiredEffect && state[i] == 0 {
			if err := visit(i); err != nil {
				return err
			}
		}
	}
	if requestIndex >= 0 && state[requestIndex] == 0 {
		if err := visit(requestIndex); err != nil {
			return err
		}
	}
	if err := visit(v.response); err != nil {
		return err
	}
	p.consumers = maps.Clone(consumers)
	active := len(p.order)
	// Still reject broken references and cycles in disconnected subgraphs.
	for i := range nodes {
		if state[i] == 0 {
			if err := visit(i); err != nil {
				return err
			}
		}
	}
	for _, n := range p.order[active:] {
		p.unused = append(p.unused, *v.fail(ids[n.ID], "id", "unused node"))
	}
	p.order = p.order[:active]
	return nil
}
