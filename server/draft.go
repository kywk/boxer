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

type operation struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"`
}

var operations = []operation{{"customer", "GET", "/customers/{id}"}, {"policies", "GET", "/customers/{id}/policies"}}
var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
var pathPattern = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)*/\{id\}(/[a-zA-Z0-9_-]+)*$`)

func (d draft) validEndpoint() bool {
	t := d.Trigger
	return strings.TrimSpace(d.Name) != "" && len(d.Name) <= 200 && t.Method == "GET" && len(t.Host) >= 2 && len(t.Host) <= 253 && hostPattern.MatchString(t.Host) && len(t.Path) <= 512 && pathPattern.MatchString(t.Path)
}

func (d draft) compile(flow string, rev int64, gateway string) (string, error) {
	if !d.validEndpoint() {
		return "", invalid("trigger")
	}
	if len(d.Steps) != len(operations) {
		return "", invalid("steps")
	}
	steps := make([]contracts.Step, len(operations))
	for i, op := range operations {
		if d.Steps[i] != (step{op.ID, op.ID}) {
			return "", invalid("steps.operationRef")
		}
		steps[i] = contracts.Step{ID: op.ID, Method: op.Method, URL: gateway + op.Path}
	}
	r := d.Response
	if r.Status != 200 || len(r.Body) == 0 {
		return "", invalid("response")
	}
	body, err := json.Marshal(r.Body)
	if err != nil {
		return "", err
	}
	p := contracts.Plan{PlanVersion: contracts.PlanVersion, FlowID: flow, Revision: rev, Steps: steps, Response: contracts.Response{Status: r.Status, Headers: r.Headers, Body: body}}
	if p.ValidateExecutable() != nil {
		return "", invalid("response")
	}
	plan, err := json.Marshal(p)
	return string(plan), err
}
