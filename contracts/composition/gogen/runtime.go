package gogen

import (
	_ "embed"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/boxer/contracts/composition"
	"github.com/boxer/contracts/composition/gogen/internal/typed"
	"gopkg.in/yaml.v3"
)

//go:embed internal/typed/source.go
var typedSource []byte

func writeRuntime(dir string) error {
	files, err := composition.RuntimeSources()
	if err != nil {
		return err
	}
	for pkg, src := range map[string]map[string][]byte{"composition": files, "typed": {"source.go": typedSource}} {
		dst := filepath.Join(dir, "internal", pkg)
		if err := os.MkdirAll(dst, 0755); err != nil {
			return err
		}
		for name, data := range src {
			if err := os.WriteFile(filepath.Join(dst, name), data, 0644); err != nil {
				return err
			}
		}
	}
	return nil
}

// Inspect contract fields only. A static JSON value may legitimately have a cache key.
func rejectCache(source *yaml.Node) error {
	if source == nil {
		return nil
	}
	var check func(*yaml.Node, string) error
	check = func(n *yaml.Node, level string) error {
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, value := n.Content[i].Value, n.Content[i+1]
			if level != "document" && strings.Contains(strings.ToLower(key), "cache") {
				return fmt.Errorf("%s: cache unsupported", key)
			}
			if level == "document" && key == "spec" {
				return check(value, "spec")
			}
			if level == "spec" && key == "nodes" {
				for _, node := range value.Content {
					if err := check(node, "node"); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	return check(source.Content[0], "document")
}

func validatedPlan(f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) (operation, error) {
	var empty operation
	env := *e
	if env.Source == nil || len(env.Source.Content) == 0 {
		env.Source = typed.Source(env.Spec)
	}
	services := map[string]string{}
	allow := func(name, dest string) bool {
		base, err := binding(e.Spec, name)
		if err != nil || dest != e.Spec.Services[name].URL {
			return false
		}
		services[name] = base
		return true
	}
	if f.Source != nil {
		if len(f.Source.Content) == 0 {
			return empty, fmt.Errorf("missing flow source root")
		}
		if err := composition.Validate(f, &env, allow); err != nil {
			return empty, err
		}
	}
	flow := *f
	flow.Source = typed.Source(flow.Spec)
	if err := composition.Validate(&flow, &env, allow); err != nil {
		return empty, err
	}
	for _, src := range []*yaml.Node{f.Source, flow.Source} {
		if err := rejectCache(src); err != nil {
			return empty, err
		}
	}
	spec := flow.Spec
	if _, err := parameters(spec.Endpoint.Path); err != nil {
		return empty, err
	}
	simple := composition.Flow{Mode: spec.Mode, Endpoint: spec.Endpoint, Upstream: spec.Upstream, Nodes: spec.Nodes}
	basic := reflect.DeepEqual(simple, spec)
	for _, n := range spec.Nodes {
		switch n.Type {
		case "static", "set", "call", "jq", "response", "service_request", "validation", "merge", "parallel", "allSettled", "forEach", "branch", "switch":
		default:
			return empty, fmt.Errorf("%s: unsupported node %s", n.ID, n.Type)
		}
		if n.Path != "" {
			if _, err := parameters(n.Path); err != nil {
				return empty, fmt.Errorf("%s: %w", n.ID, err)
			}
		}
		if n.Type == "response" && n.Status != 0 && !jsonStatus(n.Status) {
			return empty, fmt.Errorf("%s: unsupported JSON status", n.ID)
		}
		seen := map[string]bool{}
		for k, v := range n.Headers {
			key := http.CanonicalHeaderKey(k)
			if seen[key] || strings.IndexFunc(v, func(r rune) bool { return r < 32 || r == 127 }) >= 0 {
				return empty, fmt.Errorf("%s: invalid header", n.ID)
			}
			seen[key] = true
			switch key {
			case "Content-Type":
				if v != "application/json" {
					return empty, fmt.Errorf("%s: unsupported content type", n.ID)
				}
			case "Accept", "Accept-Language", "Content-Language", "Cache-Control", "X-Request-Id", "X-Trace-Id", "Retry-After":
			default:
				return empty, fmt.Errorf("%s: unsupported header %q", n.ID, k)
			}
		}
		plain := composition.Node{ID: n.ID, Type: n.Type, Inputs: n.Inputs, Service: n.Service, Method: n.Method, Path: n.Path, JQ: n.JQ, OutputMode: n.OutputMode, Status: n.Status}
		if n.Type == "response" {
			plain.Headers = n.Headers
		}
		basic = basic && reflect.DeepEqual(n, plain)
	}
	if basic {
		if op, err := plan(spec, e.Spec); err == nil {
			return op, nil
		}
	}
	code, err := literal(reflect.ValueOf(spec))
	if err != nil {
		return empty, err
	}
	return operation{Route: spec.Endpoint.Path, Upstream: spec.Upstream, Services: services, Flow: code}, nil
}

// Only type names from the contract and quoted data enter generated code.
func literal(v reflect.Value) (string, error) {
	t := v.Type().String()
	var parts []string
	add := func(prefix string, value reflect.Value) error {
		s, err := literal(value)
		if err == nil {
			parts = append(parts, prefix+s)
		}
		return err
	}
	switch v.Kind() {
	case reflect.Interface:
		if v.IsNil() {
			return "nil", nil
		}
		return literal(v.Elem())
	case reflect.Struct:
		if v.Type().PkgPath() != reflect.TypeOf(composition.Flow{}).PkgPath() {
			return "", fmt.Errorf("unsupported literal type %s", t)
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Field(i).IsZero() {
				continue
			}
			if err := add(v.Type().Field(i).Name+":", v.Field(i)); err != nil {
				return "", err
			}
		}
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if err := add("", v.Index(i)); err != nil {
				return "", err
			}
		}
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String {
			return "", fmt.Errorf("expected string keys")
		}
		keys := v.MapKeys()
		slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(a.String(), b.String()) })
		for _, k := range keys {
			if err := add(strconv.Quote(k.String())+":", v.MapIndex(k)); err != nil {
				return "", err
			}
		}
	case reflect.String:
		return strconv.Quote(v.String()), nil
	case reflect.Bool:
		return strconv.FormatBool(v.Bool()), nil
	case reflect.Int:
		return strconv.FormatInt(v.Int(), 10), nil
	case reflect.Int64:
		return "int64(" + strconv.FormatInt(v.Int(), 10) + ")", nil
	case reflect.Uint64:
		return "uint64(" + strconv.FormatUint(v.Uint(), 10) + ")", nil
	case reflect.Float64:
		if math.IsNaN(v.Float()) || math.IsInf(v.Float(), 0) {
			return "", fmt.Errorf("non-finite JSON number")
		}
		return "float64(" + strconv.FormatFloat(v.Float(), 'g', -1, 64) + ")", nil
	default:
		return "", fmt.Errorf("unsupported literal type %s", t)
	}
	if len(parts) == 0 {
		return t + "{}", nil
	}
	sep := ", "
	if t == "[]composition.Node" || t == "composition.Flow" || t == "composition.Node" {
		sep = ",\n"
	} else {
		return t + "{" + strings.Join(parts, sep) + "}", nil
	}
	return t + "{\n" + strings.Join(parts, sep) + ",\n}", nil
}
