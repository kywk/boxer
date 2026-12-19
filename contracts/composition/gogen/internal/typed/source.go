// Package typed reconstructs the field presence used by composition validation
// for Go literals without carrying the original YAML or editor data.
package typed

import (
	"reflect"
	"strings"

	"gopkg.in/yaml.v3"
)

func Source(spec any) *yaml.Node {
	root := &yaml.Node{Kind: yaml.MappingNode}
	root.Content = []*yaml.Node{{Value: "spec"}, fields(reflect.ValueOf(spec))}
	return &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{root}}
}

func fields(v reflect.Value) *yaml.Node {
	n := &yaml.Node{Kind: yaml.MappingNode}
	if v.Kind() != reflect.Struct {
		return n
	}
	for i := 0; i < v.NumField(); i++ {
		f := v.Type().Field(i)
		value := v.Field(i)
		name := f.Tag.Get("yaml")
		if name == "" {
			name = strings.ToLower(f.Name)
		}
		// Explicit null is legal in these two required literal positions.
		if value.IsZero() && !(name == "value" && v.FieldByName("Type").String() == "static") && !(name == "default" && v.FieldByName("OnError").String() == "default") {
			continue
		}
		child := fields(value)
		if name == "nodes" {
			child.Kind = yaml.SequenceNode
			for j := 0; j < value.Len(); j++ {
				child.Content = append(child.Content, fields(value.Index(j)))
			}
		}
		n.Content = append(n.Content, &yaml.Node{Value: name}, child)
	}
	return n
}
