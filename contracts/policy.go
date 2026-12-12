package contracts

import (
	"encoding/base64"
	"net/http"
	"os"
	"regexp"
	"strings"
)

type profile struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Root      string `json:"root"`
	SecretRef string `json:"secretRef,omitempty"`
	Header    string `json:"header,omitempty"`
}

var (
	profileID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	envName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	apiHeader = regexp.MustCompile(`^(apikey|api-key|x-[a-z0-9-]+)$`)
)

func profiles() (map[string]profile, error) {
	var list []profile
	if !strictJSON([]byte(os.Getenv("BOXER_CREDENTIAL_PROFILES")), &list) {
		return nil, UnsupportedCapability
	}
	index := map[string]profile{}
	for _, p := range list {
		if !profileID.MatchString(p.ID) || strings.TrimSpace(p.Name) == "" || index[p.ID].ID != "" {
			return nil, UnsupportedCapability
		}
		index[p.ID] = p
	}
	return index, nil
}

// With no request, check bindings without requiring control-plane access to secrets.
func authorize(p Plan, r *http.Request) ([]stepAuth, error) {
	if len(p.Steps) > 30 {
		return nil, UnsupportedCapability
	}
	roots := approvedRoots()
	ids := map[string]bool{}
	var index map[string]profile
	auth := make([]stepAuth, len(p.Steps))
	for i, s := range p.Steps {
		root := targetRoot(s.URL)
		if !identifier.MatchString(s.ID) || ids[s.ID] || s.Method != "GET" || !roots[root] {
			return nil, UnsupportedCapability
		}
		if s.NestedFlowID != "" && !approvedNestedTarget(root, s.NestedFlowID) {
			return nil, UnsupportedCapability
		}
		ids[s.ID] = true
		if s.CredentialRef == "" {
			auth[i].client = gatewayClient
			continue
		}
		var err error
		if index == nil {
			index, err = profiles()
			if err != nil {
				return nil, err
			}
		}
		pr := index[s.CredentialRef]
		bound, err := origin(pr.Root)
		if err != nil || bound != root {
			return nil, UnsupportedCapability
		}
		auth[i], err = pr.bind(root, r)
		if err != nil {
			return nil, err
		}
	}
	return auth, nil
}

var loopback = regexp.MustCompile(`^http://127\.0\.0\.1(:[0-9]+)?$`)

type stepAuth struct {
	header http.Header
	client *http.Client
	oauth  *oauthConfig
}

func (p profile) bind(root string, r *http.Request) (stepAuth, error) {
	a := stepAuth{client: gatewayClient}
	if p.SecretRef == nestingKeyEnv {
		return a, UnsupportedCapability
	}
	if p.Type == "oauth2" || p.Type == "mtls" {
		if !strings.HasPrefix(root, "https://") || !envName.MatchString(p.SecretRef) || p.Header != "" {
			return a, UnsupportedCapability
		}
		if r == nil {
			return a, nil
		}
		return bindTLS(p.Type, []byte(os.Getenv(p.SecretRef)))
	}
	var err error
	a.header, err = p.resolveHeader(root, r)
	return a, err
}

func (p profile) resolveHeader(root string, r *http.Request) (http.Header, error) {
	if p.Type != "none" && !strings.HasPrefix(root, "https://") && !loopback.MatchString(root) {
		return nil, UnsupportedCapability
	}
	name := "Authorization"
	switch p.Type {
	case "none", "pass-through":
		if p.SecretRef != "" || p.Header != "" {
			return nil, UnsupportedCapability
		}
		if p.Type == "none" {
			return nil, nil
		}
	case "api-key", "basic":
		if !envName.MatchString(p.SecretRef) {
			return nil, UnsupportedCapability
		}
		if p.Type == "basic" {
			if p.Header != "" {
				return nil, UnsupportedCapability
			}
		} else {
			name = p.Header
			if name == "" {
				name = "X-API-Key"
			}
			lower := strings.ToLower(name)
			if strings.EqualFold(name, budgetHeader) || len(name) > 64 || !apiHeader.MatchString(lower) || strings.HasPrefix(lower, "x-forwarded") || strings.HasPrefix(lower, "x-kong-") {
				return nil, UnsupportedCapability
			}
		}
	default:
		return nil, UnsupportedCapability
	}
	if r == nil {
		return nil, nil
	}
	var value string
	if p.Type == "pass-through" {
		values := r.Header.Values(name)
		if len(values) != 1 {
			return nil, UnsupportedCapability
		}
		value = values[0]
	} else {
		value = os.Getenv(p.SecretRef)
	}
	if len(value) > 8192 || strings.TrimSpace(value) == "" || strings.IndexFunc(value, func(c rune) bool { return c < 32 || c > 126 }) >= 0 {
		return nil, UnsupportedCapability
	}
	if p.Type == "basic" {
		user, password, ok := strings.Cut(value, ":")
		if !ok || user == "" || password == "" {
			return nil, UnsupportedCapability
		}
		value = "Basic " + base64.StdEncoding.EncodeToString([]byte(value))
	}
	h := http.Header{}
	h.Set(name, value)
	return h, nil
}
