package gogen

import (
	_ "embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/boxer/contracts/composition"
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

func validatedPlan(f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) (operation, error) {
	op, err := validateTarget(f, e)
	if err != nil {
		return operation{}, err
	}
	spec := f.Spec
	// Template restrictions only select the implementation. Any other
	// validated flow can still use the full runtime.
	simple := composition.Flow{Mode: spec.Mode, Endpoint: spec.Endpoint, Upstream: spec.Upstream, Nodes: spec.Nodes}
	basic := reflect.DeepEqual(simple, spec)
	for _, n := range spec.Nodes {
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
		return operation{}, err
	}
	op.Flow = code
	return op, nil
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
		// Flow.OnError is an anonymous struct in the contract.
		if v.Type() != reflect.TypeOf(composition.Flow{}.OnError) && v.Type().PkgPath() != reflect.TypeOf(composition.Flow{}).PkgPath() {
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
