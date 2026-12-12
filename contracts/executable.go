package contracts

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var (
	gatewayRoot = regexp.MustCompile(`^https?://[a-zA-Z0-9][a-zA-Z0-9.-]*(:([0-9]{1,5}))?/?$`)
	headerValue = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
)

func gateway() (string, error) {
	raw := os.Getenv("BOXER_GATEWAY_URL")
	match := gatewayRoot.FindStringSubmatch(raw)
	if match == nil {
		return "", UnsupportedCapability
	}
	if match[2] != "" {
		port, _ := strconv.Atoi(match[2])
		if port < 1 || port > 65535 {
			return "", UnsupportedCapability
		}
	}
	return strings.TrimSuffix(raw, "/"), nil
}

// ValidateExecutable checks both D1 and the common Go/Kong B01 subset.
func (p Plan) ValidateExecutable() error {
	_, err := compile(p)
	return err
}

// Reparse a private copy so callers cannot change validated targets or headers.
func compile(input Plan) (Plan, error) {
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > 65536 {
		return Plan{}, InvalidPlan
	}
	p, err := ParsePlan(raw)
	if err != nil {
		return Plan{}, err
	}
	if p.Revision > 9007199254740991 {
		return Plan{}, InvalidPlan
	}
	for name, value := range p.Response.Headers {
		if name != "X-Boxer-Test" || !headerValue.MatchString(value) {
			return Plan{}, UnsupportedCapability
		}
	}
	switch p.Response.Status {
	case 204, 205, 304:
		if len(p.Steps) > 0 || string(p.Response.Body) != "null" {
			return Plan{}, InvalidPlan
		}
	}
	if len(p.Steps) == 0 {
		return p, p.ValidateFixedResponse()
	}
	root, err := gateway()
	if err != nil {
		return Plan{}, err
	}
	customer := root + "/customers/{id}"
	if len(p.Steps) != 2 || p.Steps[0] != (Step{"customer", "GET", customer}) ||
		p.Steps[1] != (Step{"policies", "GET", customer + "/policies"}) {
		return Plan{}, UnsupportedCapability
	}
	if _, err = p.mapping(); err != nil {
		return Plan{}, err
	}
	return p, nil
}

func (p Plan) mapping() (map[string]string, error) {
	var fields map[string]string
	if json.Unmarshal(p.Response.Body, &fields) != nil || len(fields) == 0 || len(fields) > 16 {
		return nil, UnsupportedCapability
	}
	for _, ref := range fields {
		if ref != "$customer" && ref != "$policies" && ref != "$policies.items" {
			return nil, UnsupportedCapability
		}
	}
	return fields, nil
}
