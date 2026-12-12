package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
)

var catalogID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)
var staticPath = regexp.MustCompile(`^(/[A-Za-z0-9_-]+)+$`)
var rootURL = regexp.MustCompile(`^https?://[A-Za-z0-9][A-Za-z0-9.-]*(:([0-9]{1,5}))?(/[A-Za-z0-9_-]+)*$`)
var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var headerName = regexp.MustCompile(`(?i)^x-[a-z0-9-]+$`)

type profile struct{ ID, Name, Type, Root, SecretRef, Header string }

func profiles() ([]profile, error) {
	raw := os.Getenv("BOXER_CREDENTIAL_PROFILES")
	if raw == "" {
		return nil, nil
	}
	var ps []profile
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&ps) != nil || ps == nil || dec.Decode(new(any)) != io.EOF {
		return nil, fail(503)
	}
	seen := map[string]bool{}
	for _, p := range ps {
		if !catalogID.MatchString(p.ID) || seen[p.ID] || strings.TrimSpace(p.Name) == "" || !validRoot(p.Root) {
			return nil, fail(503)
		}
		seen[p.ID] = true
		switch p.Type {
		case "none", "pass-through":
			if p.SecretRef != "" || p.Header != "" {
				return nil, fail(503)
			}
		case "api-key", "basic", "oauth2", "mtls":
			if !envName.MatchString(p.SecretRef) || p.Header != "" && (p.Type != "api-key" || !headerName.MatchString(p.Header) || strings.HasPrefix(strings.ToLower(p.Header), "x-forwarded-")) {
				return nil, fail(503)
			}
		default:
			return nil, fail(503)
		}
	}
	return ps, nil
}

func validRoot(raw string) bool {
	m := rootURL.FindStringSubmatch(raw)
	if m == nil {
		return false
	}
	if m[2] == "" {
		return true
	}
	n, _ := strconv.Atoi(m[2])
	return n > 0 && n <= 65535
}

func (s *server) destination(mode, root, ref string) (string, error) {
	switch mode {
	case "gateway":
		if root != "" && root != s.gateway {
			return "", invalid("root")
		}
		root = s.gateway
	case "direct":
		found := false
		for _, v := range strings.Split(os.Getenv("BOXER_DIRECT_ROOTS"), ",") {
			if strings.TrimSuffix(strings.TrimSpace(v), "/") == root {
				found = true
			}
		}
		if !found {
			return "", invalid("root")
		}
	default:
		return "", invalid("mode")
	}
	if !validRoot(root) {
		return "", invalid("root")
	}
	if ref == "" {
		return root, nil
	}
	ps, err := profiles()
	if err != nil {
		return "", err
	}
	for _, p := range ps {
		if p.ID != ref || p.Root != root {
			continue
		}
		// Token exchange and client certificates require executor support.
		switch p.Type {
		case "none":
			return root, nil
		case "pass-through", "basic", "api-key":
			if !strings.HasPrefix(root, "https://") {
				break
			}
			if p.Type == "pass-through" {
				return root, nil
			}
			value := os.Getenv(p.SecretRef)
			if strings.TrimSpace(value) == "" || strings.ContainsAny(value, "\r\n\x00") || p.Type == "basic" && !strings.Contains(value, ":") {
				break
			}
			return root, nil
		}
	}
	return "", invalid("credentialRef")
}

func (s *server) listProfiles(w http.ResponseWriter, r request) error {
	ps, err := profiles()
	if err != nil {
		return err
	}
	data := []object{}
	for _, p := range ps {
		data = append(data, object{"id": p.ID, "name": p.Name, "type": p.Type})
	}
	return reply(w, 200, data)
}
