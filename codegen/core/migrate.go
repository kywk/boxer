package core

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"strings"

	"github.com/boxer/codegen/ir"
)

type Step struct {
	ID          string          `json:"id"`
	Ref         string          `json:"operationRef"`
	Optional    bool            `json:"optional,omitempty"`
	Fallback    json.RawMessage `json:"fallback,omitempty"`
	MaxAttempts int             `json:"maxAttempts,omitempty"`
	TimeoutMs   int             `json:"timeoutMs,omitempty"`
	DelayMs     int             `json:"delayMs,omitempty"`
}

type Draft struct {
	Version int    `json:"draftVersion"`
	Name    string `json:"name"`
	Trigger struct {
		Method string `json:"method"`
		Host   string `json:"host"`
		Path   string `json:"path"`
	} `json:"trigger"`
	Steps    []Step          `json:"steps"`
	Program  json.RawMessage `json:"program,omitempty"`
	OnError  json.RawMessage `json:"onError,omitempty"`
	Response struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    map[string]string `json:"body"`
	} `json:"response"`
}

var (
	hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	endpoint    = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*/:([a-zA-Z_][a-zA-Z0-9_]*)(/[a-zA-Z0-9_-]+)*$`)
	managedPath = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*/\{id\}(/[a-zA-Z0-9_-]+)*$`)
	mapping     = regexp.MustCompile(`^\s*(?:"([A-Za-z_][A-Za-z0-9_-]*)"|'([A-Za-z_][A-Za-z0-9_-]*)')\s*:\s*([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)*)\s*$`)
	headerValue = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func reserved(k string) bool {
	switch k {
	case "__proto__", "prototype", "constructor", "true", "false", "null":
		return true
	}
	return false
}

// Migrate emits only a draft. The catalog must still authorize and resolve every ref.
func Migrate(f ir.GatewayIR, host string, refs map[string]string, confirmOptional bool) (*Draft, error) {
	bad := func(id, field string) error {
		return problem("managed", id, field, "請核對目錄操作或手動重建此節點")
	}
	if f.Version != "1.0" {
		return nil, bad(f.ID, "version")
	}
	if !hostPattern.MatchString(host) || len(host) < 2 || len(host) > 253 {
		return nil, bad(f.ID, "trigger.host")
	}
	m := endpoint.FindStringSubmatch(f.Trigger.Path)
	if f.Trigger.Method != "GET" || m == nil || len(f.Trigger.Path) > 512 || len(f.Name) > 200 || strings.TrimSpace(f.Name) == "" {
		return nil, bad(f.ID, "trigger")
	}
	d := &Draft{Version: 1, Name: f.Name}
	d.Trigger.Method = "GET"
	d.Trigger.Host = host
	d.Trigger.Path = strings.Replace(f.Trigger.Path, ":"+m[2], "{id}", 1)
	if !managedPath.MatchString(d.Trigger.Path) || len(d.Trigger.Path) > 512 {
		return nil, bad(f.ID, "trigger.path")
	}
	d.Response.Status = 200
	d.Response.Body = map[string]string{}
	d.Response.Headers = map[string]string{}
	// Validate the graph on a copy after consuming migration-only fields.
	f.Nodes = append([]ir.Node(nil), f.Nodes...)
	steps := map[string]Step{}
	ids := map[string]bool{}
	for i := range f.Nodes {
		n := &f.Nodes[i]
		n.Config = maps.Clone(n.Config)
		switch n.Type {
		case "http-call":
			ref := refs[n.ID]
			if !name.MatchString(ref) || len(ref) > 128 {
				return nil, bad(n.ID, "operationRef")
			}
			if n.GetString("method") != "" && n.GetString("method") != "GET" {
				return nil, bad(n.ID, "method")
			}
			if !managedPath.MatchString(strings.ReplaceAll(n.GetString("path"), "${ctx.params."+m[2]+"}", "{id}")) {
				return nil, bad(n.ID, "path")
			}
			if ids[n.OutputVar] || reserved(n.OutputVar) {
				return nil, bad(n.ID, "outputVar")
			}
			ids[n.OutputVar] = true
			s, err := managedStep(*n, ref, confirmOptional)
			if err != nil {
				return nil, err
			}
			steps[n.ID] = s
			delete(n.Config, "retry")
			delete(n.Config, "fallback")
		case "response":
			if n.GetInt("statusCode", 200) != 200 {
				return nil, bad(n.ID, "statusCode")
			}
			if raw, ok := n.Config["headers"]; ok {
				h, ok := raw.(map[string]any)
				if !ok {
					return nil, bad(n.ID, "headers")
				}
				for k, v := range h {
					str, _ := v.(string)
					if k != "X-Boxer-Test" || !headerValue.MatchString(str) {
						return nil, bad(n.ID, "headers")
					}
					d.Response.Headers[k] = str
				}
				delete(n.Config, "headers")
			}
		default:
			return nil, bad(n.ID, "type."+n.Type)
		}
	}
	if len(refs) != len(steps) || len(steps) == 0 {
		return nil, bad(f.ID, "operationRef")
	}
	if err := CheckExport(&f, "managed"); err != nil {
		return nil, err
	}
	infos, order, err := AnalyzeGraph(&f)
	if err != nil {
		return nil, err
	}
	for _, id := range order {
		n := infos[id].Node
		if n.Type == "http-call" {
			d.Steps = append(d.Steps, steps[id])
			continue
		}
		body := strings.TrimSpace(n.GetString("body"))
		if !strings.HasPrefix(body, "{") || !strings.HasSuffix(body, "}") {
			return nil, bad(id, "body")
		}
		for _, entry := range strings.Split(body[1:len(body)-1], ",") {
			match := mapping.FindStringSubmatch(entry)
			if match == nil {
				return nil, bad(id, "body")
			}
			k, src := match[1]+match[2], match[3]
			parts := strings.Split(src, ".")
			if reserved(k) || !ids[parts[0]] || d.Response.Body[k] != "" || len(d.Response.Body) >= 16 {
				return nil, bad(id, "body."+k)
			}
			for _, p := range parts {
				if reserved(p) {
					return nil, bad(id, "body."+k)
				}
			}
			d.Response.Body[k] = "$" + src
		}
	}
	return d, nil
}

func managedStep(n ir.Node, ref string, confirm bool) (Step, error) {
	s := Step{ID: n.OutputVar, Ref: ref}
	bad := func(field string) error {
		return problem("managed", n.ID, field, "請確認重試與選用策略，選用呼叫需 -confirm-optional")
	}
	if t := n.GetInt("timeout", 3000); t <= 0 || t > 3000 {
		return s, bad("timeout")
	} else if t != 3000 {
		s.TimeoutMs = t
	}
	if raw, ok := n.Config["retry"]; ok {
		r, ok := raw.(map[string]any)
		if !ok || keys(r, "maxAttempts backoff delay") != "" || r["backoff"] != nil && r["backoff"] != "fixed" {
			return s, bad("retry")
		}
		retry := ir.Node{Config: r}
		attempts, delay := retry.GetInt("maxAttempts", 1), retry.GetInt("delay", 1000)
		for k, v := range map[string]int{"maxAttempts": attempts, "delay": delay} {
			if _, ok := r[k]; ok && (retry.GetInt(k, -1) != v || fmt.Sprint(r[k]) != fmt.Sprint(v)) {
				return s, bad("retry." + k)
			}
		}
		if attempts < 1 || attempts > 3 || delay < 1 || delay > 1000 {
			return s, bad("retry")
		}
		if attempts > 1 {
			s.MaxAttempts = attempts
			s.DelayMs = delay
		}
	}
	if raw, ok := n.Config["fallback"]; ok {
		fb, ok := raw.(map[string]any)
		if !ok || keys(fb, "strategy value") != "" {
			return s, bad("fallback")
		}
		value, present := fb["value"]
		switch fb["strategy"] {
		case "error":
			if present {
				return s, bad("fallback.value")
			}
		case "skip", "default-value":
			if !confirm || present != (fb["strategy"] == "default-value") {
				return s, bad("fallback")
			}
			s.Optional = true
			if present {
				b, err := json.Marshal(value)
				if err != nil {
					return s, err
				}
				s.Fallback = b
			}
		default:
			return s, bad("fallback.strategy")
		}
	}
	return s, nil
}
