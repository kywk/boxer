package contracts

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strconv"
	"strings"
)

type values = map[string]any

func decode(data json.RawMessage) (any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	err := d.Decode(&v)
	return v, err
}

type kind uint8

const (
	unknown kind = iota
	boolean
	number
	text
	array
	object
	null
	partial // defined on only some paths
)

type scope map[string]kind

func safeKey(k string) bool {
	return k != "__proto__" && k != "prototype" && k != "constructor"
}

func validName(k string) bool { return identifier.MatchString(k) && safeKey(k) }

type expression struct {
	kind    kind
	literal any
	path    []string
	op      string
	args    []expression
}

func referenceExpr(v any, names scope) (expression, bool) {
	s, ok := v.(string)
	if !ok || !strings.HasPrefix(s, "$") {
		return expression{}, false
	}
	path := strings.Split(s[1:], ".")
	k, ok := names[path[0]]
	if !ok || k == partial || len(path) > 64 {
		return expression{}, false
	}
	for _, part := range path[1:] {
		if k != unknown && k != object || !segment.MatchString(part) || !safeKey(part) || strings.Trim(part, "0123456789") == "" {
			return expression{}, false
		}
		k = unknown
	}
	return expression{kind: k, path: path}, true
}

func (e expression) accepts(k kind) bool { return e.kind == unknown || e.kind == k }

func parseExpr(v any, names scope) (expression, bool) {
	e := expression{literal: v}
	switch x := v.(type) {
	case string:
		if strings.HasPrefix(x, "$") {
			return referenceExpr(x, names)
		}
		e.kind = text
	case bool:
		e.kind = boolean
	case json.Number:
		e.kind = number
	case nil:
		e.kind = null
	case []any:
		e.kind = array
		if !literalOnly(x) {
			return expression{}, false
		}
	case values:
		if arg, ok := x["count"]; ok {
			a, valid := referenceExpr(arg, names)
			return expression{kind: number, op: "count", args: []expression{a}}, len(x) == 1 && valid && a.accepts(array)
		}
		if arg, ok := x["eq"]; ok {
			pair, _ := arg.([]any)
			if len(x) != 1 || len(pair) != 2 {
				return expression{}, false
			}
			a, ok1 := parseExpr(pair[0], names)
			b, ok2 := parseExpr(pair[1], names)
			return expression{kind: boolean, op: "eq", args: []expression{a, b}}, ok1 && ok2 && a.kind != object && a.kind != array && b.kind != object && b.kind != array && (a.accepts(b.kind) || b.kind == unknown)
		}
		e.kind = object
		if !literalOnly(x) {
			return expression{}, false
		}
	default:
		return expression{}, false
	}
	return e, true
}

func literalOnly(v any) bool {
	switch x := v.(type) {
	case string:
		return !strings.HasPrefix(x, "$")
	case values:
		for k, y := range x {
			if !safeKey(k) || strings.HasPrefix(k, "$") || !literalOnly(y) {
				return false
			}
		}
	case []any:
		for _, y := range x {
			if !literalOnly(y) {
				return false
			}
		}
	}
	return true
}

func (e expression) eval(vars values) (any, error) {
	if e.path != nil {
		var v any = vars
		for _, k := range e.path {
			m, _ := v.(values)
			var ok bool
			v, ok = m[k]
			if !ok {
				return nil, errMapping
			}
		}
		return v, nil
	}
	if e.op == "" {
		return e.literal, nil
	}
	a, err := e.args[0].eval(vars)
	if err != nil {
		return nil, err
	}
	if e.op == "count" {
		list, ok := a.([]any)
		if !ok {
			return nil, errMapping
		}
		return json.Number(strconv.Itoa(len(list))), nil
	}
	b, err := e.args[1].eval(vars)
	if err != nil {
		return nil, err
	}
	switch x := a.(type) {
	case json.Number:
		y, ok := b.(json.Number)
		if ok {
			// Bound decimal expansion before comparing JSON numbers exactly.
			if len(x) > 128 || len(y) > 128 {
				return nil, errMapping
			}
			l, lok := new(big.Rat).SetString(string(x))
			r, rok := new(big.Rat).SetString(string(y))
			if lok && rok {
				return l.Cmp(r) == 0, nil
			}
		}
	case string:
		if y, ok := b.(string); ok {
			return x == y, nil
		}
	case bool:
		if y, ok := b.(bool); ok {
			return x == y, nil
		}
	case nil:
		if b == nil {
			return true, nil
		}
	}
	return nil, errMapping
}
