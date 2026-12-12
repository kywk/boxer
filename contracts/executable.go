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
func compile(input Plan) (*executable, error) {
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > 65536 {
		return nil, InvalidPlan
	}
	p, err := ParsePlan(raw)
	if err != nil {
		return nil, err
	}
	if p.Revision > 9007199254740991 {
		return nil, InvalidPlan
	}
	for name, value := range p.Response.Headers {
		if name != "X-Boxer-Test" || !headerValue.MatchString(value) {
			return nil, UnsupportedCapability
		}
	}
	switch p.Response.Status {
	case 204, 205, 304:
		if len(p.Steps) > 0 || p.Program != nil || string(p.Response.Body) != "null" {
			return nil, InvalidPlan
		}
	}
	if len(p.Steps) == 0 && p.Program == nil {
		return &executable{Plan: p}, p.ValidateFixedResponse()
	}
	if _, err = authorize(p, nil); err != nil {
		return nil, err
	}
	return compileProgram(p)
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
