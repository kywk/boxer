package contracts

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

type oauthConfig struct {
	TokenURL     string `json:"tokenURL"`
	ClientID     string `json:"clientId"`
	ClientSecret string `json:"clientSecret"`
	Scope        string `json:"scope"`
}

type mtlsConfig struct {
	Cert string `json:"certPEM"`
	Key  string `json:"keyPEM"`
}

func bindTLS(kind string, raw []byte) (stepAuth, error) {
	if len(raw) > 1<<20 {
		return stepAuth{}, UnsupportedCapability
	}
	switch kind {
	case "oauth2":
		var cfg oauthConfig
		if !strictJSON(raw, &cfg) || strings.TrimSpace(cfg.ClientID) == "" || strings.TrimSpace(cfg.ClientSecret) == "" {
			return stepAuth{}, UnsupportedCapability
		}
		u, err := url.Parse(cfg.TokenURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Contains(cfg.TokenURL, "#") {
			return stepAuth{}, UnsupportedCapability
		}
		return stepAuth{client: gatewayClient, oauth: &cfg}, nil
	case "mtls":
		var cfg mtlsConfig
		if !strictJSON(raw, &cfg) {
			return stepAuth{}, UnsupportedCapability
		}
		pair, err := tls.X509KeyPair([]byte(cfg.Cert), []byte(cfg.Key))
		if err != nil {
			return stepAuth{}, UnsupportedCapability
		}
		// Clone the verified transport per binding, including a fresh connection pool.
		client := *gatewayClient
		tr := client.Transport.(*http.Transport).Clone()
		if tr.TLSClientConfig == nil {
			tr.TLSClientConfig = &tls.Config{}
		}
		tr.TLSClientConfig.Certificates = []tls.Certificate{pair}
		client.Transport = tr
		return stepAuth{client: &client}, nil
	default:
		return stepAuth{}, UnsupportedCapability
	}
}

var bearerToken = regexp.MustCompile(`^[A-Za-z0-9._~+/-]+=*$`)

func (c *oauthConfig) exchange(ctx context.Context) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}
	if c.Scope != "" {
		form.Set("scope", c.Scope)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", UnsupportedCapability
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(url.QueryEscape(c.ClientID), url.QueryEscape(c.ClientSecret))
	res, err := gatewayClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "", InvalidPlan
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return "", err
	}
	// Ignore extension fields but reject duplicate keys and ambiguous token types.
	var fields map[string]json.RawMessage
	var token, kind string
	if len(data) > limit || !strictJSON(data, &fields) || fields["error"] != nil ||
		json.Unmarshal(fields["token_type"], &kind) != nil || !strings.EqualFold(kind, "Bearer") ||
		json.Unmarshal(fields["access_token"], &token) != nil || len(token) > 8192 || !bearerToken.MatchString(token) {
		return "", InvalidPlan
	}
	return token, nil
}
