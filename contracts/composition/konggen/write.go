// Package konggen emits DB-less Kong configuration for validated B2 flows.
package konggen

import (
	"os"
	"path/filepath"
	"regexp"

	"github.com/boxer/contracts/composition"
	"gopkg.in/yaml.v3"
)

var parameter = regexp.MustCompile(`\{[A-Za-z][A-Za-z0-9_]*\}`)

func routePath(path string) string {
	result := "~^"
	start := 0
	for _, span := range parameter.FindAllStringIndex(path, -1) {
		result += regexp.QuoteMeta(path[start:span[0]]) + "[^/]+"
		start = span[1]
	}
	return result + regexp.QuoteMeta(path[start:]) + "$"
}

// Write uses the original nodes to preserve omitted fields and YAML key spelling.
func Write(dir string, f *composition.Document[composition.Flow], e *composition.Document[composition.Environment]) error {
	var source struct {
		Spec struct{ Nodes []map[string]any }
	}
	if err := f.Source.Decode(&source); err != nil {
		return err
	}
	services := map[string]string{}
	dependencies := []string{"boxer"}
	for _, n := range f.Spec.Nodes {
		if n.Type == "call" {
			services[n.Service] = e.Spec.Services[n.Service].URL
		}
	}
	endpoint := f.Spec.Endpoint
	config := map[string]any{"mode": "aggregate", "path": endpoint.Path, "nodes": source.Spec.Nodes, "services": services}
	route := map[string]any{
		"name": f.Metadata.Name, "methods": []string{endpoint.Method}, "paths": []string{routePath(endpoint.Path)}, "strip_path": false,
		"plugins": []any{map[string]any{"name": "boxer", "config": config}},
	}
	if err := writeYAML(dir, "kong.yaml", map[string]any{"_format_version": "3.0", "routes": []any{route}}); err != nil {
		return err
	}
	return writeYAML(dir, "dependencies.yaml", map[string]any{"plugins": dependencies, "services": services})
}

func writeYAML(dir, name string, v any) error {
	data, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0600)
}
