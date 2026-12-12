package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type operation struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
}
type imported struct {
	operation
	Fields []string `json:"fields"`
}

var openAPI3 = regexp.MustCompile(`^3\.[0-9]+\.[0-9]+$`)

func (op operation) valid() bool {
	return catalogID.MatchString(op.ID) && op.Method == "GET" && len(op.Path) <= 512 && (staticPath.MatchString(op.Path) || pathPattern.MatchString(op.Path))
}

// Extract field names only. Never fetch documents or persist examples, servers or security values.
func schemaFields(spec, schema object, prefix string, fields *[]string, depth int) error {
	if depth > 16 || len(*fields) > 512 || schema == nil {
		return invalid("spec.schema")
	}
	if ref, ok := schema["$ref"]; ok {
		path, _ := ref.(string)
		key, local := strings.CutPrefix(path, "#/components/schemas/")
		components, _ := spec["components"].(object)
		schemas, _ := components["schemas"].(object)
		target, _ := schemas[key].(object)
		if !local || len(schema) != 1 {
			return invalid("spec.$ref")
		}
		return schemaFields(spec, target, prefix, fields, depth+1)
	}
	for _, k := range []string{"allOf", "anyOf", "oneOf", "not"} {
		if _, ok := schema[k]; ok {
			return invalid("spec.schema")
		}
	}
	if raw, ok := schema["items"]; ok {
		items, _ := raw.(object)
		return schemaFields(spec, items, prefix+"[]", fields, depth+1)
	}
	if raw, ok := schema["properties"]; ok {
		props, ok := raw.(object)
		if !ok {
			return invalid("spec.properties")
		}
		for key, v := range props {
			if !catalogID.MatchString(key) {
				return invalid("spec.properties")
			}
			name := prefix + "." + key
			*fields = append(*fields, name)
			child, _ := v.(object)
			if err := schemaFields(spec, child, name, fields, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func parseSpec(spec object) ([]imported, error) {
	version, _ := spec["openapi"].(string)
	paths, _ := spec["paths"].(object)
	if !openAPI3.MatchString(version) || len(paths) == 0 {
		return nil, invalid("spec")
	}
	ops := []imported{}
	for path, v := range paths {
		item, _ := v.(object)
		for k := range item {
			switch k {
			case "get", "parameters", "servers", "summary", "description":
			default:
				return nil, invalid("spec.paths")
			}
		}
		get, _ := item["get"].(object)
		id, _ := get["operationId"].(string)
		op := imported{operation{id, "GET", path}, []string{}}
		if !op.valid() || get["$ref"] != nil || get["requestBody"] != nil {
			return nil, invalid("spec.paths.get")
		}
		for _, src := range []object{item, get} {
			if raw, exists := src["parameters"]; exists {
				params, ok := raw.([]any)
				if !ok {
					return nil, invalid("spec.parameters")
				}
				for _, param := range params {
					p, _ := param.(object)
					name, _ := p["name"].(string)
					loc, _ := p["in"].(string)
					if !catalogID.MatchString(name) || !slices.Contains([]string{"path", "query", "header", "cookie"}, loc) || p["$ref"] != nil {
						return nil, invalid("spec.parameters")
					}
					op.Fields = append(op.Fields, loc+"."+name)
				}
			}
		}
		if raw, exists := get["responses"]; exists {
			responses, _ := raw.(object)
			if len(responses) == 0 {
				return nil, invalid("spec.responses")
			}
			for code, value := range responses {
				resp, ok := value.(object)
				if !ok || resp["$ref"] != nil || !catalogID.MatchString(code) {
					return nil, invalid("spec.responses")
				}
				if raw, exists := resp["content"]; exists {
					content, _ := raw.(object)
					media, _ := content["application/json"].(object)
					schema, _ := media["schema"].(object)
					if err := schemaFields(spec, schema, "response."+code, &op.Fields, 0); err != nil {
						return nil, err
					}
				}
			}
		}
		slices.Sort(op.Fields)
		ops = append(ops, op)
	}
	slices.SortFunc(ops, func(a, b imported) int { return strings.Compare(a.ID, b.ID) })
	return ops, nil
}

func (s *server) addOperation(w http.ResponseWriter, r request) error {
	var op operation
	if err := r.decode(&op); err != nil {
		return err
	}
	if !op.valid() {
		return invalid("operation")
	}
	return s.saveOperations(w, r, []imported{{op, []string{}}}, true, true)
}
func (s *server) importSpec(w http.ResponseWriter, r request) error {
	var body struct {
		Spec  object
		Apply *bool
	}
	if err := r.decode(&body); err != nil {
		return err
	}
	if body.Apply == nil {
		return invalid("apply")
	}
	ops, err := parseSpec(body.Spec)
	if err != nil {
		return err
	}
	return s.saveOperations(w, r, ops, *body.Apply, false)
}

func (s *server) saveOperations(w http.ResponseWriter, r request, ops []imported, apply, manual bool) error {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	service := r.PathValue("serviceId")
	if err = lockCatalog(tx, r.workspace); err != nil {
		return err
	}
	var mode, root, ref string
	err = tx.QueryRow("SELECT mode,root,credential_ref FROM catalog_services WHERE workspace=$1 AND id=$2", r.workspace, service).Scan(&mode, &root, &ref)
	if err != nil {
		return err
	}
	if _, err = s.destination(mode, root, ref); err != nil {
		return err
	}
	diff := map[string][]imported{"added": {}, "updated": {}, "unchanged": {}, "conflicts": {}}
	seen := map[string]bool{}
	for _, op := range ops {
		if seen[op.ID] {
			return invalid("spec.operationId")
		}
		seen[op.ID] = true
		fields, _ := json.Marshal(op.Fields)
		var same, equal bool
		err = tx.QueryRow(`SELECT provider=$1 AND service=$2 AND path=$4,fields=$5::jsonb
   FROM catalog_visible WHERE consumer=$1 AND id=$3`, r.workspace, service, op.ID, op.Path, string(fields)).Scan(&same, &equal)
		kind := "conflicts"
		switch {
		case errors.Is(err, sql.ErrNoRows):
			var taken bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT FROM catalog_operations WHERE workspace=$1 AND service=$2 AND path=$3)", r.workspace, service, op.Path).Scan(&taken); err != nil {
				return err
			}
			if !taken {
				kind = "added"
			}
		case err != nil:
			return err
		case same && equal:
			kind = "unchanged"
		case same:
			kind = "updated"
		}
		diff[kind] = append(diff[kind], op)
		if !apply {
			continue
		}
		if kind == "conflicts" || manual && kind != "added" {
			return fail(409)
		}
		if kind == "unchanged" {
			continue
		}
		_, err = tx.Exec(`INSERT INTO catalog_operations(workspace,service,id,path,fields) VALUES ($1,$2,$3,$4,$5)
   ON CONFLICT(workspace,id) DO UPDATE SET fields=excluded.fields`, r.workspace, service, op.ID, op.Path, string(fields))
		if err != nil {
			return catalogError(err)
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if manual {
		return reply(w, 201, ops[0].operation)
	}
	return reply(w, 200, object{"applied": apply, "diff": diff, "operations": ops})
}
