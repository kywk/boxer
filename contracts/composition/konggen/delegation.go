package konggen

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/itchyny/gojq"
)

// HTTPDelegation describes one effective HTTP route. It never consumes flow nodes.
type HTTPDelegation struct {
	Environment JQEnvironment  `yaml:"environment"`
	Config      map[string]any `yaml:"config"`
}

type JQEnvironment struct {
	Target       string                  `yaml:"target"`
	Version      string                  `yaml:"version"`
	Installed    map[string]string       `yaml:"installed"`
	Capabilities map[string]JQCapability `yaml:"capabilities"`
	Existing     []string                `yaml:"existing"`
}

// JQCapability records evidence for this binding, including ordering and buffering.
type JQCapability struct {
	Version        string   `yaml:"version"`
	VerifiedBodies []string `yaml:"verified_bodies"`
	Fields         []string `yaml:"fields"`
}

type JQPlugin struct {
	Name   string         `yaml:"name"`
	Config map[string]any `yaml:"config"`
}

// CompileHTTPDelegation returns one plugin entry without applying defaults.
func CompileHTTPDelegation(d HTTPDelegation) (JQPlugin, error) {
	e := d.Environment
	if e.Target != "jq" && e.Target != "boxer-jq" {
		return JQPlugin{}, fmt.Errorf("environment.target 必須指定 jq 或 boxer-jq")
	}
	if strings.TrimSpace(e.Version) == "" || e.Installed[e.Target] != e.Version {
		return JQPlugin{}, fmt.Errorf("%s 未安裝或版本不符", e.Target)
	}
	cap, ok := e.Capabilities[e.Target]
	if !ok || cap.Version != e.Version {
		return JQPlugin{}, fmt.Errorf("%s 缺少相符版本的能力清單", e.Target)
	}
	if e.Existing == nil {
		return JQPlugin{}, fmt.Errorf("缺少 environment.existing 本文處理清單")
	}
	for _, body := range e.Existing {
		if body != "request" && body != "response" {
			return JQPlugin{}, fmt.Errorf("未知的既有本文方向 %q", body)
		}
	}
	for key, value := range d.Config {
		if err := validateJQField(e.Target, key, value, cap.Fields); err != nil {
			return JQPlugin{}, err
		}
	}
	active := false
	for _, body := range []string{"request", "response"} {
		if _, ok := d.Config[body+"_jq_program"]; !ok {
			continue
		}
		active = true
		if slices.Contains(e.Existing, body) {
			return JQPlugin{}, fmt.Errorf("%s 本文已有轉換", body)
		}
		if !slices.Contains(cap.VerifiedBodies, body) {
			return JQPlugin{}, fmt.Errorf("%s 本文委派尚未驗證", body)
		}
	}
	if !active {
		return JQPlugin{}, fmt.Errorf("至少指定一個 HTTP 本文 jq 程式")
	}
	return JQPlugin{Name: e.Target, Config: d.Config}, nil
}

// Mirrors the conservative token restrictions in boxer-jq/schema.lua.
var jqWord = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

func restrictedProgram(s string) bool {
	if strings.ContainsAny(s, "\x00$#\\") {
		return true
	}
	for _, word := range jqWord.FindAllString(s, -1) {
		switch word {
		case "import", "include", "module", "modulemeta", "env", "input", "inputs", "input_filename", "input_line_number", "debug", "stderr", "halt", "halt_error", "def", "recurse", "repeat", "until", "while":
			return true
		}
	}
	return false
}

func validateJQField(target, key string, value any, fields []string) error {
	if !slices.Contains(fields, key) {
		return fmt.Errorf("config.%s 未列入能力清單", key)
	}
	invalid := fmt.Errorf("config.%s 型別或值無效", key)
	switch key {
	case "request_jq_program", "response_jq_program":
		s, ok := value.(string)
		if !ok || strings.TrimSpace(s) == "" {
			return invalid
		}
		if target == "boxer-jq" && (len(s) > 4096 || restrictedProgram(s)) {
			return invalid
		}
		if _, err := gojq.Parse(s); err != nil {
			return fmt.Errorf("config.%s 未通過 gojq 語法預檢", key)
		}
	case "request_if_media_type", "response_if_media_type":
		a, ok := value.([]any)
		if !ok {
			return invalid
		}
		for _, v := range a {
			if _, ok := v.(string); !ok {
				return invalid
			}
		}
	case "response_if_status_code":
		a, ok := value.([]any)
		if !ok {
			return invalid
		}
		for _, v := range a {
			n, ok := v.(int)
			if !ok || n < 100 || n > 599 {
				return invalid
			}
		}
	case "request_jq_program_options", "response_jq_program_options":
		opts, ok := value.(map[string]any)
		if !ok {
			return invalid
		}
		for name, v := range opts {
			switch name {
			case "ascii_output", "compact_output", "join_output", "raw_output", "sort_keys":
				if _, ok := v.(bool); !ok {
					return invalid
				}
			default:
				return fmt.Errorf("未知選項 config.%s.%s", key, name)
			}
		}
	default:
		return fmt.Errorf("未知欄位 config.%s", key)
	}
	return nil
}
