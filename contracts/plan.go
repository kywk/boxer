// Package contracts defines the Boxer Kong plugin payload and runtime capabilities.
package contracts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"
)

const (
	PluginName  = "boxer"
	PlanVersion = 1
)

type Plugin struct {
	Name   string `json:"name"`
	Config Config `json:"config"`
}

type Config struct {
	Plan     string `json:"plan"`
	PlanHash string `json:"plan_hash"`
}

type Plan struct {
	PlanVersion int             `json:"planVersion"`
	FlowID      string          `json:"flowId"`
	Revision    int64           `json:"revision"`
	Steps       []Step          `json:"steps"`
	Program     json.RawMessage `json:"program,omitempty"`
	OnError     json.RawMessage `json:"onError,omitempty"`
	Response    Response        `json:"response"`
}

// Step identifies an approved operation.
type Step struct {
	NestedFlowID  string          `json:"nestedFlowId,omitempty"`
	ID            string          `json:"id"`
	Method        string          `json:"method"`
	URL           string          `json:"url"`
	Optional      bool            `json:"optional,omitempty"`
	Fallback      json.RawMessage `json:"fallback,omitempty"`
	MaxAttempts   int             `json:"maxAttempts,omitempty"`
	TimeoutMs     int             `json:"timeoutMs,omitempty"`
	DelayMs       int             `json:"delayMs,omitempty"`
	CredentialRef string          `json:"credentialRef,omitempty"`
}

type Response struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers,omitempty"`
	Body    json.RawMessage   `json:"body"`
}

type Code string

func (c Code) Error() string { return string(c) }

const (
	InvalidPlugin         Code = "INVALID_PLUGIN"
	HashMismatch          Code = "PLAN_HASH_MISMATCH"
	InvalidPlan           Code = "INVALID_PLAN"
	UnsupportedVersion    Code = "UNSUPPORTED_PLAN_VERSION"
	UnsupportedCapability Code = "UNSUPPORTED_CAPABILITY"
)

// PlanHash hashes the exact decoded config.plan string, including whitespace.
func PlanHash(plan string) string {
	sum := sha256.Sum256([]byte(plan))
	return hex.EncodeToString(sum[:])
}

func ParsePlugin(data []byte) (Plan, error) {
	var plugin Plugin
	if !strictJSON(data, &plugin) || plugin.Name != PluginName || plugin.Config.Plan == "" || plugin.Config.PlanHash == "" {
		return Plan{}, InvalidPlugin
	}
	return plugin.Config.Parse()
}

func (c Config) Parse() (Plan, error) {
	if PlanHash(c.Plan) != c.PlanHash {
		return Plan{}, HashMismatch
	}
	return ParsePlan([]byte(c.Plan))
}

// ParsePlan validates the version and structure. Check capabilities before execution.
func ParsePlan(data []byte) (Plan, error) {
	if len(data) > 65536 {
		return Plan{}, InvalidPlan
	}
	var header map[string]json.RawMessage
	var version *int
	if json.Unmarshal(data, &header) != nil || json.Unmarshal(header["planVersion"], &version) != nil || version == nil {
		return Plan{}, InvalidPlan
	}
	if *version != PlanVersion {
		return Plan{}, UnsupportedVersion
	}
	var p Plan
	if !strictJSON(data, &p) || strings.TrimSpace(p.FlowID) == "" || p.Revision < 1 || p.Steps == nil || len(p.Response.Body) == 0 || p.Response.Status < 200 || p.Response.Status > 599 {
		return Plan{}, InvalidPlan
	}
	for _, s := range p.Steps {
		if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.Method) == "" || strings.TrimSpace(s.URL) == "" {
			return Plan{}, InvalidPlan
		}
	}
	return p, nil
}

// ValidateFixedResponse checks a parsed plan against the D1 runtime.
func (p Plan) ValidateFixedResponse() error {
	if p.PlanVersion != PlanVersion {
		return UnsupportedVersion
	}
	if len(p.Steps) > 0 || p.Program != nil || p.OnError != nil {
		return UnsupportedCapability
	}
	dec := json.NewDecoder(bytes.NewReader(p.Response.Body))
	dec.UseNumber()
	var body any
	if dec.Decode(&body) != nil {
		return InvalidPlan
	}
	if hasReference(body) {
		return UnsupportedCapability
	}
	return nil
}

var reference = regexp.MustCompile(`^\$[A-Za-z_][A-Za-z0-9_-]*(\.[A-Za-z0-9_-]+)*$`)

func hasReference(value any) bool {
	switch v := value.(type) {
	case string:
		return reference.MatchString(v)
	case []any:
		for _, item := range v {
			if hasReference(item) {
				return true
			}
		}
	case map[string]any:
		for _, item := range v {
			if hasReference(item) {
				return true
			}
		}
	}
	return false
}
