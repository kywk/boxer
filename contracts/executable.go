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

func origin(raw string) (string, error) {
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

// ValidateExecutable checks the common Go/Kong runtime capabilities.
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
	if _, err = authorize(p, nil); err != nil {
		return Plan{}, err
	}
	if _, err = p.mapping(); err != nil {
		return Plan{}, err
	}
	return p, nil
}

var (
	identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	segment    = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

func approvedRoots() map[string]bool {
	roots := map[string]bool{}
	for _, raw := range append(strings.Split(os.Getenv("BOXER_DIRECT_ROOTS"), ","), os.Getenv("BOXER_GATEWAY_URL")) {
		if root, err := origin(strings.Trim(raw, " ")); err == nil {
			roots[root] = true
		}
	}
	return roots
}

func targetRoot(target string) string {
	_, rest, ok := strings.Cut(target, "://")
	_, path, slash := strings.Cut(rest, "/")
	if !ok || !slash {
		return ""
	}
	seen := false
	for _, part := range strings.Split(path, "/") {
		if part == "{id}" && !seen {
			seen = true
			continue
		}
		if !segment.MatchString(part) {
			return ""
		}
	}
	return target[:len(target)-len(path)-1]
}

func (p Plan) mapping() (map[string]string, error) {
	var fields map[string]string
	if len(p.Response.Body) > 0 && p.Response.Body[0] == '"' {
		var ref string
		if json.Unmarshal(p.Response.Body, &ref) != nil {
			return nil, UnsupportedCapability
		}
		fields = map[string]string{"": ref}
	} else if json.Unmarshal(p.Response.Body, &fields) != nil || len(fields) == 0 || len(fields) > 30 {
		return nil, UnsupportedCapability
	}
	ids := map[string]bool{}
	for _, s := range p.Steps {
		ids["$"+s.ID] = true
	}
	for _, ref := range fields {
		parts := strings.Split(ref, ".")
		if !ids[parts[0]] || len(parts) > 64 {
			return nil, UnsupportedCapability
		}
		for _, key := range parts[1:] {
			if !segment.MatchString(key) {
				return nil, UnsupportedCapability
			}
		}
	}
	return fields, nil
}
