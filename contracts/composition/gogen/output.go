package gogen

import (
	"bytes"
	"embed"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"text/template"
)

//go:embed *.tmpl
var sources embed.FS

func writeProject(dir string, proj project) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("output directory must be empty")
	}
	tmpl, err := parseTemplates()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Join(dir, "cmd/server"), 0755); err != nil {
		return err
	}
	write := func(name, source string, value any) error {
		data, err := render(tmpl, name, source, value)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name), data, 0644)
	}
	for _, name := range []string{"go.mod", "go.sum", "handler.go", "cmd/server/main.go"} {
		if err := write(name, filepath.Base(name), proj); err != nil {
			return err
		}
	}
	if proj.HasRuntime {
		if err := writeRuntime(dir); err != nil {
			return err
		}
		if err := write("runtime.go", "runtime.go", proj); err != nil {
			return err
		}
	}
	for _, op := range proj.Operations {
		source := "operation.go"
		if op.Flow != "" {
			source = "flow.go"
		}
		if err := write("flow_"+strings.ToLower(op.Name)+"_handler.go", source, op); err != nil {
			return err
		}
	}
	return nil
}

func parseTemplates() (*template.Template, error) {
	return template.New("").Funcs(template.FuncMap{
		"parts": func(path string) []string { return strings.Split(path[1:], "/") },
		"param": func(s string) string {
			if strings.HasPrefix(s, "{") {
				return s[1 : len(s)-1]
			}
			return ""
		},
		"key":  func(s string) string { return strings.TrimPrefix(s, "request.path.") },
		"call": func(s string) string { return strings.TrimSuffix(s, ".body") },
	}).ParseFS(sources, "*.tmpl")
}

func render(tmpl *template.Template, name, source string, value any) ([]byte, error) {
	var buf bytes.Buffer
	if err := tmpl.ExecuteTemplate(&buf, source+".tmpl", value); err != nil {
		return nil, err
	}
	data := buf.Bytes()
	if strings.HasSuffix(name, ".go") {
		formatted, err := format.Source(data)
		if err != nil {
			return nil, fmt.Errorf("format %s: %w", name, err)
		}
		return formatted, nil
	}
	return data, nil
}
