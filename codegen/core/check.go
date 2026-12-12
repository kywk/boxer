package core

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/blues/jsonata-go"
	"github.com/boxer/codegen/ir"
)

var (
	ident = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]{0,63}$`)
	name  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)
	route = regexp.MustCompile(`^/[a-zA-Z0-9_/:.-]*$`)
	path  = regexp.MustCompile(`^/([a-zA-Z0-9_/.?=&%-]|\$\{ctx\.params\.[a-zA-Z0-9_]+\})*$`)
)

func problem(target, id, field, fix string) error {
	return fmt.Errorf("%s 節點 %q 欄位 %s 不支援或無效，%s", target, id, field, fix)
}

func keys(m map[string]any, allowed string) string {
	for k := range m {
		if !slices.Contains(strings.Fields(allowed), k) {
			return "config." + k
		}
	}
	return ""
}

func validUpstream(n ir.Node) bool {
	u := n.GetUpstream()
	if !name.MatchString(u.Name) || u.URL != "" {
		return false
	}
	if _, ok := n.Config["upstream"].(string); ok {
		return true
	}
	m, ok := n.Config["upstream"].(map[string]any)
	return ok && keys(m, "name provider") == "" && (m["provider"] == nil || m["provider"] == "kong" || m["provider"] == "k8s-service")
}

// The two templates share only static field reads, scalar equality,
// count and flat object construction. Reject dynamic JSONata functions.
const fieldPath = `[a-zA-Z_][a-zA-Z_0-9]*(?:\.[a-zA-Z_][a-zA-Z_0-9]*)*`
const literal = `(?:"[^"\\]*"|'[^'\\]*'|true|false|null|-?[0-9]+(?:\.[0-9]+)?)`
const atom = `(?:` + fieldPath + `|` + literal + `|\$count\(\s*` + fieldPath + `\s*\))`
const member = `\s*(?:"[a-zA-Z_][a-zA-Z0-9_-]*"|'[a-zA-Z_][a-zA-Z0-9_-]*')\s*:\s*` + atom + `\s*`

var expression = regexp.MustCompile(`^\s*(?:` + atom + `(?:\s*=\s*` + atom + `)?|\{(?:` + member + `(?:,` + member + `)*)?\})\s*$`)
var unsafeKey = regexp.MustCompile(`\b(__proto__|constructor|prototype)\b`)

func validExpr(s string) bool {
	if strings.ContainsAny(s, "\r\n\x60") || strings.Contains(s, "]=]") || !expression.MatchString(s) || unsafeKey.MatchString(s) {
		return false
	}
	_, err := jsonata.Compile(s)
	return err == nil
}

var fields = map[string]string{
	"http-call": "upstream path method timeout",
	"condition": "expression",
	"switch":    "expression cases hasDefault",
	"transform": "expression engine",
	"fork":      "strategy",
	"join":      "strategy expression",
	"response":  "statusCode body",
}

// CheckExport covers the legacy templates only. It does not authorize upstreams.
func CheckExport(f *ir.GatewayIR, target string) error {
	bad := func(id, field string) error {
		return problem(target, id, field, "請修正 v1.0 設定或改用已支援此功能的受管流程")
	}
	if f.Version != "1.0" {
		return bad(f.ID, "version")
	}
	if !name.MatchString(f.ID) || strings.ContainsAny(f.Name, "\r\n") {
		return bad(f.ID, "id/name")
	}
	methods := []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	if !slices.Contains(methods, f.Trigger.Method) || !route.MatchString(f.Trigger.Path) {
		return bad(f.ID, "trigger")
	}
	if len(f.Nodes) == 0 || len(f.Nodes) > 50 {
		return bad(f.ID, "nodes")
	}
	if f.ExecutionHints != nil && len(f.ExecutionHints.ParallelGroups) > 0 {
		return bad(f.ID, "executionHints.parallelGroups")
	}
	nodes := map[string]ir.Node{}
	in, out := map[string][]string{}, map[string][]ir.Edge{}
	for _, n := range f.Nodes {
		if !name.MatchString(n.ID) || nodes[n.ID].ID != "" {
			return bad(n.ID, "id")
		}
		nodes[n.ID] = n
	}
	for _, e := range f.Edges {
		if nodes[e.Source].ID == "" || nodes[e.Target].ID == "" {
			return bad(e.Source, "edges.target")
		}
		in[e.Target] = append(in[e.Target], e.Source)
		out[e.Source] = append(out[e.Source], e)
	}
	roots, calls := 0, 0
	joins := map[string]bool{}
	for _, n := range f.Nodes {
		id := n.ID
		if len(in[id]) == 0 {
			roots++
		}
		allowed, ok := fields[n.Type]
		if !ok {
			return bad(id, "type."+n.Type)
		}
		for k, v := range n.Config {
			if v == nil {
				return bad(id, "config."+k)
			}
		}
		if k := keys(n.Config, allowed); k != "" {
			return bad(id, k)
		}
		if n.Type == "http-call" || n.Type == "transform" || n.Type == "join" {
			if !ident.MatchString(n.OutputVar) || reserved(n.OutputVar) {
				return bad(id, "outputVar")
			}
		} else if n.OutputVar != "" {
			return bad(id, "outputVar")
		}
		expected := []string{""}
		switch n.Type {
		case "http-call":
			calls++
			if calls > 30 {
				return bad(id, "http-call")
			}
			if !validUpstream(n) {
				return bad(id, "upstream")
			}
			if !path.MatchString(n.GetString("path")) {
				return bad(id, "path")
			}
			if _, ok := n.Config["method"]; ok && !slices.Contains(methods, n.GetString("method")) {
				return bad(id, "method")
			}
			if t := n.GetInt("timeout", -1); n.Config["timeout"] != nil && (t <= 0 || t > 2147483647 || fmt.Sprint(n.Config["timeout"]) != fmt.Sprint(t)) {
				return bad(id, "timeout")
			}
		case "transform", "condition", "switch":
			if !validExpr(n.GetString("expression")) {
				return bad(id, "expression")
			}
			if n.Type == "transform" && n.Config["engine"] != nil && n.Config["engine"] != "jsonata" {
				return bad(id, "engine")
			}
			if n.Type == "condition" {
				expected = []string{"true", "false"}
			}
			if n.Type == "switch" {
				if v, ok := n.Config["hasDefault"]; ok {
					if _, ok := v.(bool); !ok {
						return bad(id, "hasDefault")
					}
				}
				expected = nil
				cases := n.GetStringSlice("cases")
				raw, _ := n.Config["cases"].([]any)
				if len(cases) == 0 || len(cases) != len(raw) {
					return bad(id, "cases")
				}
				for i, c := range cases {
					if strings.ContainsAny(c, "\r\n\"\\") || slices.Contains(cases[:i], c) {
						return bad(id, "cases")
					}
					expected = append(expected, fmt.Sprintf("case:%d", i))
				}
				if n.GetBool("hasDefault", true) {
					expected = append(expected, "default")
				}
			}
		case "fork":
			if s := n.Config["strategy"]; s != nil && s != "all" {
				return bad(id, "strategy")
			}
			if len(out[id]) < 2 || len(out[id]) > 10 {
				return bad(id, "branches")
			}
			var join string
			var branches, outputs []string
			for _, e := range out[id] {
				b := nodes[e.Target]
				if e.SourceHandle != "" || b.Type != "http-call" || len(in[b.ID]) != 1 || len(out[b.ID]) != 1 || slices.Contains(outputs, b.OutputVar) {
					return bad(id, "branches")
				}
				j := out[b.ID][0].Target
				if nodes[j].Type != "join" || join != "" && join != j {
					return bad(id, "join")
				}
				join = j
				branches = append(branches, b.ID)
				outputs = append(outputs, b.OutputVar)
			}
			if !slices.Equal(branches, in[join]) {
				return bad(id, "join.order")
			}
			joins[join] = true
			continue
		case "join":
			switch n.Config["strategy"] {
			case nil, "merge", "array":
				if n.Config["expression"] != nil {
					return bad(id, "expression")
				}
			case "custom":
				if !validExpr(n.GetString("expression")) {
					return bad(id, "expression")
				}
			default:
				return bad(id, "strategy")
			}
		case "response":
			expected = nil
			if !validExpr(n.GetString("body")) {
				return bad(id, "body")
			}
			if v, ok := n.Config["statusCode"]; ok {
				status := n.GetInt("statusCode", 0)
				if status < 200 || status > 599 || status == 204 || fmt.Sprint(v) != fmt.Sprint(status) {
					return bad(id, "statusCode")
				}
			}
		}
		for _, e := range out[id] {
			i := slices.Index(expected, e.SourceHandle)
			if i < 0 {
				return bad(id, "sourceHandle."+e.SourceHandle)
			}
			expected = slices.Delete(expected, i, i+1)
		}
		if len(expected) > 0 {
			return bad(id, "edges")
		}
	}
	for _, n := range f.Nodes {
		if n.Type == "join" && !joins[n.ID] {
			return bad(n.ID, "join")
		}
	}
	if roots != 1 {
		return bad(f.ID, "root")
	}
	if _, err := topoSort(f); err != nil {
		return bad(f.ID, "edges.cycle")
	}
	return nil
}
