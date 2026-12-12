package main

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/boxer/contracts"
)

type trigger struct {
	Method string `json:"method"`
	Host   string `json:"host"`
	Path   string `json:"path"`
}
type step struct {
	ID  string `json:"id"`
	Ref string `json:"operationRef"`
}
type response struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    map[string]string `json:"body"`
}
type draft struct {
	Version  int64    `json:"draftVersion"`
	Name     string   `json:"name"`
	Trigger  trigger  `json:"trigger"`
	Steps    []step   `json:"steps"`
	Response response `json:"response"`
}

var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
var pathPattern = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*/\{id\}(/[a-zA-Z0-9_-]+)*$`)

func (d draft) validEndpoint() bool {
	t := d.Trigger
	return strings.TrimSpace(d.Name) != "" && len(d.Name) <= 200 && t.Method == "GET" && len(t.Host) >= 2 && len(t.Host) <= 253 && hostPattern.MatchString(t.Host) && len(t.Path) <= 512 && pathPattern.MatchString(t.Path)
}

var stepID = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
var fieldRef = regexp.MustCompile(`^\$[A-Za-z_][A-Za-z0-9_]{0,63}(\.[A-Za-z0-9_-]+)*$`)
var headerValue = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

type planStep struct {
	ID            string `json:"id"`
	Method        string `json:"method"`
	URL           string `json:"url"`
	CredentialRef string `json:"credentialRef,omitempty"`
}

func (d draft) buildPlan(flow string, rev int64, approved map[string]binding) (string, error) {
	if !d.validEndpoint() {
		return "", invalid("trigger")
	}
	if len(d.Steps) < 1 || len(d.Steps) > 30 {
		return "", invalid("steps")
	}
	ids := map[string]bool{}
	steps := make([]planStep, 0, len(d.Steps))
	for _, st := range d.Steps {
		if !stepID.MatchString(st.ID) || ids[st.ID] {
			return "", invalid("steps.id")
		}
		ids[st.ID] = true
		op, ok := approved[st.Ref]
		if !ok {
			return "", invalid("steps.operationRef")
		}
		steps = append(steps, planStep{st.ID, "GET", op.URL, op.CredentialRef})
	}
	r := d.Response
	if r.Status != 200 || len(r.Body) == 0 || len(r.Body) > 16 {
		return "", invalid("response")
	}
	for name, value := range r.Headers {
		if name != "X-Boxer-Test" || !headerValue.MatchString(value) {
			return "", invalid("response.headers")
		}
	}
	for _, ref := range r.Body {
		id, _, _ := strings.Cut(strings.TrimPrefix(ref, "$"), ".")
		if !fieldRef.MatchString(ref) || !ids[id] {
			return "", invalid("response.body")
		}
	}
	body, err := json.Marshal(r.Body)
	if err != nil {
		return "", err
	}
	plan, err := json.Marshal(struct {
		PlanVersion int                `json:"planVersion"`
		FlowID      string             `json:"flowId"`
		Revision    int64              `json:"revision"`
		Steps       []planStep         `json:"steps"`
		Response    contracts.Response `json:"response"`
	}{contracts.PlanVersion, flow, rev, steps, contracts.Response{Status: r.Status, Headers: r.Headers, Body: body}})
	if len(plan) > 65536 || rev > 9007199254740991 {
		return "", invalid("plan")
	}
	return string(plan), err
}
