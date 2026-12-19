// Package composition implements a validated subset of boxer/v1.
package composition

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

type Document[T Flow | Environment | Suite] struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string
	Metadata   struct{ Name string }
	Spec       T
	Editor     map[string]any
	File       string     `yaml:"-"`
	Source     *yaml.Node `yaml:"-"`
}

type Flow struct {
	Endpoint      Endpoint
	Mode          string
	Upstream      string
	TimeoutMS     int `yaml:"timeoutMs"`
	MaxCalls      int `yaml:"maxCalls"`
	MaxConcurrent int `yaml:"maxConcurrent"`
	Nodes         []Node
	OnError       struct{ JQ string } `yaml:"onError"`
}
type Endpoint struct{ Method, Path string }
type Node struct {
	ID, Type, Service, Method, Path, JQ string
	Inputs, Headers                     map[string]string
	Status                              int
	OutputMode                          string `yaml:"outputMode"`
	After                               []string
	Value, Default                      any
	Then, Else, Fallback                string
	Cases                               map[string]string
	Mode, Key                           string
	Branches                            []string
	Concurrency                         int
	MaxItems                            int `yaml:"maxItems"`
	Schema                              Schema
	TimeoutMS                           int   `yaml:"timeoutMs"`
	SuccessStatuses                     []int `yaml:"successStatuses"`
	Retry                               Retry
	OnError                             string `yaml:"onError"`
	Operation                           string
	TTLMS                               int  `yaml:"ttlMs"`
	FailFast                            bool `yaml:"failFast"`
	RequiredEffect                      bool `yaml:"requiredEffect"`
}
type Retry struct {
	MaxAttempts         int `yaml:"maxAttempts"`
	Safe                bool
	BackoffMS           int `yaml:"backoffMs"`
	Exponential, Jitter bool
}
type Schema struct {
	Type       string
	Required   []string
	Properties map[string]Schema
}
type Service struct{ Provider, URL string }
type Environment struct {
	Workspace string
	Cache     CacheConfig
	Services  map[string]Service
	Kong      struct{ Plugins struct{ JQ string } }
}
type Suite struct {
	Composition, Environment string
	Cases                    []Case
}
type Case struct {
	Name        string
	Request     Endpoint
	Identity    string
	RequestBody any  `yaml:"requestBody"`
	RepeatLast  bool `yaml:"repeatLast"`
	Mocks       map[string][]Reply
	Expect      struct {
		Calls map[string]struct {
			Count        int
			Method, Path string
		}
		Response Reply
	}
}
type Reply struct {
	Status  int
	DelayMS int `yaml:"delayMs"`
	Headers map[string]string
	Body    any
}

type Diagnostic struct {
	File, Node, Field, Reason, Target string
	Line, Column                      int
}

func (d *Diagnostic) Error() string {
	return fmt.Sprintf("%s:%d:%d [%s] %s %s: %s", d.File, d.Line, d.Column, d.Target, d.Node, d.Field, d.Reason)
}
func problem(file string, n *yaml.Node, id, field, reason string) error {
	return &Diagnostic{file, id, field, reason, "go", n.Line, n.Column}
}
func lookup(n *yaml.Node, keys ...string) *yaml.Node {
	for _, key := range keys {
		found := false
		for i := 0; i+1 < len(n.Content); i += 2 {
			if n.Content[i].Value == key {
				n = n.Content[i+1]
				found = true
				break
			}
		}
		if !found {
			return n
		}
	}
	return n
}

func Parse[T Flow | Environment | Suite](file string, data []byte) (*Document[T], error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var root yaml.Node
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("%s [go] YAML: %w", file, err)
	}
	if dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, fmt.Errorf("%s [go] expected one YAML document", file)
	}
	n := root.Content[0]
	d := &Document[T]{File: file, Source: &root}
	if err := check(file, n, reflect.TypeOf(*d), "", ""); err != nil {
		return nil, err
	}
	if err := n.Decode(d); err != nil {
		return nil, problem(file, n, "", "document", "invalid field value")
	}
	kind := "Composition"
	switch any(d.Spec).(type) {
	case Environment:
		kind = "Environment"
	case Suite:
		kind = "TestSuite"
	}
	if d.APIVersion != "boxer/v1" {
		return nil, problem(file, lookup(n, "apiVersion"), "", "apiVersion", "expected boxer/v1")
	}
	if d.Kind != kind {
		return nil, problem(file, lookup(n, "kind"), "", "kind", "expected "+kind)
	}
	if strings.TrimSpace(d.Metadata.Name) == "" {
		return nil, problem(file, lookup(n, "metadata", "name"), "", "metadata.name", "missing name")
	}
	if lookup(n, "spec") == n {
		return nil, problem(file, n, "", "spec", "missing spec")
	}
	return d, nil
}

// Check before decoding because YAML can silently coerce numbers to strings
// and resolve merge keys or aliases before typed decoding.
func check(file string, n *yaml.Node, t reflect.Type, id, path string) error {
	fail := func(s string) error { return problem(file, n, id, path, s) }
	tag := n.ShortTag()
	if n.Kind == yaml.AliasNode {
		return fail("aliases unsupported")
	}
	if t == reflect.TypeOf(Node{}) {
		if v := lookup(n, "id"); v.Kind == yaml.ScalarNode {
			id = v.Value
		}
	}
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		if tag != "!!map" {
			return fail("expected object")
		}
	case reflect.Slice:
		if tag != "!!seq" {
			return fail("expected array")
		}
	case reflect.String:
		if tag != "!!str" {
			return fail("expected string")
		}
	case reflect.Int:
		if tag != "!!int" {
			return fail("expected integer")
		}
	case reflect.Bool:
		if tag != "!!bool" {
			return fail("expected boolean")
		}
	}
	dynamic := reflect.TypeOf((*any)(nil)).Elem()
	switch tag {
	case "!!map":
		if n.Kind != yaml.MappingNode {
			return fail("invalid map")
		}
		fields := map[string]reflect.Type{}
		if t.Kind() == reflect.Struct {
			for i := 0; i < t.NumField(); i++ {
				f := t.Field(i)
				name := f.Tag.Get("yaml")
				if name == "-" {
					continue
				}
				if name == "" {
					name = strings.ToLower(f.Name)
				}
				fields[name] = f.Type
			}
		}
		seen := map[string]bool{}
		for i := 0; i < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			p := strings.TrimPrefix(path+"."+k.Value, ".")
			if k.Kind != yaml.ScalarNode || k.ShortTag() != "!!str" {
				return problem(file, k, id, path, "expected string key")
			}
			if seen[k.Value] {
				return problem(file, k, id, p, "duplicate key")
			}
			seen[k.Value] = true
			child := dynamic
			switch t.Kind() {
			case reflect.Map:
				child = t.Elem()
			case reflect.Struct:
				child = fields[k.Value]
				if child == nil {
					return problem(file, k, id, p, "unknown field")
				}
			}
			if err := check(file, v, child, id, p); err != nil {
				return err
			}
		}
	case "!!seq":
		if n.Kind != yaml.SequenceNode {
			return fail("invalid sequence")
		}
		child := dynamic
		if t.Kind() == reflect.Slice {
			child = t.Elem()
		}
		for i, v := range n.Content {
			if err := check(file, v, child, id, fmt.Sprintf("%s[%d]", path, i)); err != nil {
				return err
			}
		}
	case "!!str", "!!int", "!!float", "!!null", "!!bool":
		var value any
		if n.Kind != yaml.ScalarNode || n.Decode(&value) != nil {
			return fail("invalid scalar")
		}
		if _, err := json.Marshal(value); err != nil {
			return fail("invalid JSON number")
		}
	default:
		return fail("unsupported YAML tag")
	}
	return nil
}
