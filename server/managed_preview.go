package main

import (
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/boxer/contracts"
	"github.com/boxer/contracts/composition"
)

const managedCompiler = "boxer/konggen-f4-basic-v1"

type validationInput struct {
	Target      string `json:"targetId"`
	Baseline    string `json:"baseline"`
	Environment string `json:"environmentVersion"`
	Draft       string `json:"draftVersion,omitempty"`
	Revision    string `json:"revisionId,omitempty"`
}

func (v validationInput) source(tx *sql.Tx, r request, b registration) (string, error) {
	var raw string
	if v.Revision != "" {
		err := tx.QueryRow("SELECT source_yaml FROM managed_revisions WHERE workspace=$1 AND flow=$2 AND revision=$3 FOR SHARE", r.workspace, r.flow, v.Revision).Scan(&raw)
		return raw, err
	}
	err := tx.QueryRow("SELECT source_yaml FROM managed_drafts WHERE workspace=$1 AND flow=$2 AND version=$3 AND base_revision=$4 FOR SHARE", r.workspace, r.flow, v.Draft, b.current).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fail(412)
	}
	return raw, err
}

// Compare the complete compiled configuration after substituting only
// permitted leaves. Preserve node order, absent fields, maps and all inputs.
func basicDiff(before, after object) ([]object, bool) {
	changes := []object{}
	old, _ := before["nodes"].([]any)
	next, _ := after["nodes"].([]any)
	if len(old) != len(next) || len(old) == 0 {
		return nil, false
	}
	for i, n := range old {
		a, _ := n.(object)
		b, _ := next[i].(object)
		var key string
		switch a["type"] {
		case "jq":
			key = "jq"
		case "response":
			key = "status"
		default:
			continue
		}
		if a[key] != b[key] {
			changes = append(changes, object{"nodeId": a["id"], "field": key, "before": a[key], "after": b[key]})
			if value, ok := b[key]; ok {
				a[key] = value
			} else {
				delete(a, key)
			}
		}
	}
	return changes, reflect.DeepEqual(before, after)
}

func compiledConfig(f *composition.Document[composition.Flow], env *composition.Document[composition.Environment]) (object, error) {
	files, err := renderExport(f, env)
	if err != nil {
		return nil, err
	}
	raw, err := aggregateConfig(files)
	if err != nil {
		return nil, err
	}
	var config object
	err = json.Unmarshal(raw, &config)
	return config, err
}

func (s *server) managedValidate(w http.ResponseWriter, r request) error {
	var v validationInput
	if r.decode(&v) != nil || v.Target == "" || v.Environment == "" || v.Baseline == "" || (v.Revision == "") == (v.Draft == "") {
		return invalid("validation")
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	out := object{"publishable": false, "diff": []object{}, "issues": []object{}}
	evidence, config, err := s.buildPreview(tx, r, v, "Developer", out)
	if err != nil {
		return err
	}
	if evidence == nil {
		return reply(w, 200, out)
	}
	if blocked, err := managedBlocked(tx, r.workspace, r.flow); err != nil {
		return err
	} else if blocked {
		out["issues"] = []object{{"code": "DEPLOYMENT_PENDING", "target": v.Target}}
		return reply(w, 200, out)
	}
	id := rand.Text()
	var expires time.Time
	err = tx.QueryRow(`INSERT INTO managed_previews(id,workspace,flow,target,actor,evidence,candidate,expires_at)
 SELECT $1,workspace,$3,target,$5,$6,$7,least(proof_until,clock_timestamp()+interval '5 minutes')
 FROM managed_targets WHERE workspace=$2 AND target=$4 AND proof_until>clock_timestamp() RETURNING expires_at`, id, r.workspace, r.flow, v.Target, r.actor, evidence, config).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		out["issues"] = []object{{"code": "NO_WRITE_PROOF", "target": v.Target}}
		return reply(w, 200, out)
	}
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	out["previewId"], out["expiresAt"], out["publishable"] = id, expires, true
	return reply(w, 200, out)
}

func (s *server) buildPreview(tx *sql.Tx, r request, v validationInput, role string, out object) ([]byte, []byte, error) {
	reject := func(code string) ([]byte, []byte, error) {
		out["issues"] = []object{{"code": code, "target": v.Target}}
		return nil, nil, nil
	}
	b, err := s.loadRegistration(tx, r, v.Target, "")
	if err != nil {
		return nil, nil, err
	}
	if rank[b.role] < rank[role] {
		return nil, nil, fail(403)
	}
	if b.baseline != v.Baseline || b.environment != v.Environment {
		return nil, nil, fail(412)
	}
	raw, err := v.source(tx, r, b)
	if err != nil {
		return nil, nil, err
	}

	if b.restriction != "" {
		return reject(b.restriction)
	}
	base := b.base
	f, err := composition.Parse[composition.Flow]("candidate.yaml", []byte(raw))
	if err != nil || unsafeYAML(raw, "") {
		return reject("INVALID_SOURCE")
	}
	if f.Spec.Endpoint != base.Spec.Endpoint || f.Metadata.Name != base.Metadata.Name || f.Spec.Mode != "aggregate" || base.Spec.Mode != "aggregate" {
		return reject("FROZEN_BINDING")
	}
	env, dependencies, before := b.env, b.dependencies, b.config
	candidate, err := compiledConfig(f, env)
	if err != nil {
		return reject("INVALID_TARGET")
	}
	diff, ok := basicDiff(before, candidate)
	if !ok {
		return reject("FROZEN_FIELD")
	}
	hash := digest(candidate)
	out["diff"], out["artifactHash"] = diff, hash
	// Local compilation alone cannot attest native jq behavior or disclosure
	// policy. The platform must approve the exact compiled artifact.
	for _, node := range f.Spec.Nodes {
		if node.JQ != "" && !slices.Contains(b.approved, hash) {
			return reject("JQ_POLICY_REQUIRED")
		}
	}
	testResult := "not-required"
	if b.suite != "" {
		suite, err := composition.Parse[composition.Suite]("suite.yaml", []byte(b.suite))
		if err != nil || composition.Test(f, env, suite) != nil {
			return reject("TEST_FAILED")
		}
		testResult = "passed"
	}
	evidence, err := json.Marshal(object{
		"remoteHash": b.remote, "bindingHash": b.frozen, "previousHash": b.before, "input": v, "instanceId": b.instance, "routeId": b.route, "baseRevision": b.current,
		"sourceHash": contracts.PlanHash(raw), "policyVersion": b.policy, "dependencies": dependencies,
		"compiler": managedCompiler, "runtime": b.runtime, "suiteHash": contracts.PlanHash(b.suite),
		"tests": testResult, "artifactHash": hash, "diff": diff,
	})
	if err != nil {
		return nil, nil, err
	}
	config, err := json.Marshal(candidate)
	if err != nil {
		return nil, nil, err
	}

	out["tests"] = testResult
	return evidence, config, nil
}

// F4-03 calls this inside the publication transaction and again before
// applying. Confirmation, fencing and idempotency belong to the caller.
func (s *server) recheckPreview(tx *sql.Tx, r request, id string) (json.RawMessage, error) {
	var input []byte
	err := tx.QueryRow(`SELECT evidence->'input' FROM managed_previews
 WHERE workspace=$1 AND flow=$2 AND id=$3 AND expires_at>clock_timestamp() FOR SHARE`, r.workspace, r.flow, id).Scan(&input)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fail(409)
	}
	if err != nil {
		return nil, err
	}
	var v validationInput
	if err = json.Unmarshal(input, &v); err != nil {
		return nil, err
	}
	evidence, config, err := s.buildPreview(tx, r, v, "Publisher", object{})
	if err != nil {
		return nil, err
	}
	if evidence == nil {
		return nil, fail(409)
	}
	var matches bool
	err = tx.QueryRow(`SELECT evidence=$2::jsonb AND candidate=$3::jsonb AND expires_at>clock_timestamp()
 FROM managed_previews WHERE id=$1`, id, evidence, config).Scan(&matches)
	if err != nil {
		return nil, err
	}
	if !matches {
		return nil, fail(409)
	}
	return config, nil
}
