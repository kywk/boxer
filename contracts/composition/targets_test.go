package composition_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	c "github.com/boxer/contracts/composition"
	"github.com/boxer/contracts/composition/gogen"
	"github.com/boxer/contracts/composition/konggen"
	"gopkg.in/yaml.v3"
)

const targetDir = "testdata/targets"
const examples = "../../../../docs/composition/examples/"

type expectation struct{ Decision, Field, Node string }
type targetCase struct {
	ID, Variant, Flow, Environment, Suite, Semantic string
	Targets                                         struct{ Go, Kong expectation }
}

func targetCases(data []byte) ([]targetCase, error) {
	d := yaml.NewDecoder(bytes.NewReader(data))
	d.KnownFields(true)
	var list []targetCase
	if err := d.Decode(&list); err != nil {
		return nil, err
	}
	if len(list) == 0 || d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("expected one nonempty case list")
	}
	seen := map[[2]string]bool{}
	for _, tc := range list {
		key := [2]string{tc.ID, tc.Variant}
		if strings.TrimSpace(tc.ID) == "" || strings.TrimSpace(tc.Variant) == "" || seen[key] {
			return nil, fmt.Errorf("invalid or repeated case %q", key)
		}
		seen[key] = true
		paths := []string{tc.Flow, tc.Environment}
		if tc.Suite != "" {
			paths = append(paths, tc.Suite)
		}
		for _, name := range paths {
			local := strings.TrimPrefix(name, examples)
			if filepath.Base(local) != local || !strings.HasSuffix(local, ".yaml") {
				return nil, fmt.Errorf("%q: invalid fixture %q", key, name)
			}
			info, err := os.Lstat(filepath.Join(targetDir, name))
			if err != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("%q: invalid fixture %q: %v", key, name, err)
			}
		}
		for _, want := range []expectation{tc.Targets.Go, tc.Targets.Kong} {
			switch {
			case tc.Semantic == "reject" && want == (expectation{Decision: "not-run"}):
			case tc.Semantic == "accept" && want == (expectation{Decision: "accept"}):
			case tc.Semantic == "accept" && want.Decision == "reject" && strings.TrimSpace(want.Field) != "":
				flowField := want.Field == "spec.onError.jq" || want.Field == "endpoint.method" || want.Field == "endpoint.path"
				if flowField != (strings.TrimSpace(want.Node) == "") {
					return nil, fmt.Errorf("%q: invalid node for %s", key, want.Field)
				}
			default:
				return nil, fmt.Errorf("%s/%s: invalid %q expectation %+v", tc.ID, tc.Variant, tc.Semantic, want)
			}
		}
	}
	return list, nil
}

func fixture[T c.Flow | c.Environment | c.Suite](t *testing.T, name string) *c.Document[T] {
	t.Helper()
	path := filepath.Join(targetDir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := c.Parse[T](name, data)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func TestTargetCases(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(targetDir, "cases.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	list, err := targetCases(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range list {
		t.Run(tc.ID+"/"+tc.Variant, func(t *testing.T) {
			f := fixture[c.Flow](t, tc.Flow)
			e := fixture[c.Environment](t, tc.Environment)
			if tc.Suite != "" {
				if err := c.ValidateSuite(fixture[c.Suite](t, tc.Suite), f, e); err != nil {
					t.Fatal(err)
				}
			}
			err := c.Validate(f, e, func(name, url string) bool {
				return e.Spec.Services[name].URL == url || name == "redis" && url == "redis://"+e.Spec.Cache.Address
			})
			if tc.Semantic == "reject" {
				if err == nil {
					t.Fatal("expected semantic rejection")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			t.Run("go", func(t *testing.T) {
				dir := t.TempDir()
				checkTarget(t, dir, tc.Targets.Go, gogen.Write(dir, "example.org/api", f, e))
			})
			t.Run("kong", func(t *testing.T) {
				dir := t.TempDir()
				checkTarget(t, dir, tc.Targets.Kong, konggen.Write(dir, f, e))
			})
		})
	}
}

// Older errors combine several fields. Match their complete reason and node.
func checkTarget(t *testing.T, dir string, want expectation, err error) {
	t.Helper()
	files, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if want.Decision == "accept" {
		if err != nil || len(files) == 0 {
			t.Fatalf("expected output, got %v", err)
		}
		return
	}
	if err == nil || len(files) != 0 {
		t.Fatalf("expected clean rejection %+v, got %v, %v", want, err, files)
	}
	var diag *c.Diagnostic
	if errors.As(err, &diag) {
		if diag.Node != want.Node || (want.Field == "inputs.body" || want.Field == "spec.onError.jq") && diag.Target != "kong" || diag.Field != want.Field {
			t.Fatalf("want %+v, got %v", want, err)
		}
		return
	}
	reasons := map[string][]string{
		"endpoint.method": {"unsupported proxy method"},
		"endpoint.path":   {"duplicate path parameter"},
		"path":            {"unsupported path segment", "duplicate path parameter"},
		"method":          {"unsupported call method or headers"},
		"headers":         {"unsupported call method or headers", "unsupported response", "unsupported content type", "invalid header", `unsupported header "X-Other"`},
		"status":          {"unsupported JSON status", "unsupported response"},
		"type":            {"unsupported type cache"},
		"cache":           {"unsupported cache configuration (only local without address or sharedGroup)"},
		"jq":              {"unsupported jq mode or size"},
		"onError":         {"unsupported field onError"},
		"successStatuses": {"unsupported field successStatuses"},
	}
	for _, reason := range reasons[want.Field] {
		if want.Node != "" {
			reason = want.Node + ": " + reason
		}
		if strings.HasSuffix(err.Error(), ": "+reason) || strings.HasSuffix(err.Error(), ": node "+reason) {
			return
		}
	}
	t.Fatalf("want %+v, got %v", want, err)
}

func TestInvalidTargetCases(t *testing.T) {
	const row = `- {id: R, variant: v, flow: proxy.yaml, environment: redis.yaml, semantic: accept, targets: {go: {decision: accept}, kong: {decision: accept}}}
`
	if _, err := targetCases([]byte(row)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(row, "proxy.yaml", "absent.yaml", 1),
		strings.Replace(row, "proxy.yaml", "../proxy.yaml", 1),
		strings.Replace(row, "decision: accept", "decision: reject, field: status", 1),
		"[]", row + row, row + "---\n[]",
		strings.Replace(row, "kong:", "other:", 1),
		strings.Replace(row, ", kong: {decision: accept}", "", 1),
		strings.Replace(row, "decision: accept", "decision: reject", 1),
		strings.Replace(row, "semantic: accept", "semantic: reject", 1),
		strings.Replace(row, "decision: accept", "decision: unknown", 1),
	} {
		if _, err := targetCases([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}
