package kongadmin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type admin struct {
	root, token string
	client      *http.Client
}

func rootURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", errors.New("invalid Kong URL")
	}
	return u.String(), nil
}

// Never follow redirects, including redirects within the same Admin API.
func newAdmin() (admin, error) {
	root, err := rootURL(os.Getenv("BOXER_KONG_ADMIN"))
	return admin{root, os.Getenv("BOXER_KONG_TOKEN"), &http.Client{
		Timeout:       5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, err
}

var errAdmin = errors.New("Kong Admin API result unconfirmed")

func (a admin) call(ctx context.Context, method, path string, body, out any) error {
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			return errAdmin
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, a.root+path, &buf)
	if err != nil {
		return errAdmin
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if a.token != "" {
		req.Header.Set("Kong-Admin-Token", a.token)
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return errAdmin
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != 408 {
			return errors.New("Kong Admin API rejected request: " + http.StatusText(resp.StatusCode))
		}
		return errAdmin
	}
	const max = 8 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || len(b) > max || json.Unmarshal(b, out) != nil {
		return errAdmin
	}
	return nil
}

// Rebuild pagination locally. Kong's next URL must never receive credentials.
func list[T any](ctx context.Context, a admin, path string) ([]T, error) {
	all := []T{}
	query := "?size=100"
	seen := map[string]bool{}
	for {
		var page struct {
			Data         []T
			Next, Offset string
		}
		if err := a.call(ctx, "GET", path+query, nil, &page); err != nil {
			return nil, err
		}
		if page.Data == nil {
			return nil, errAdmin
		}
		all = append(all, page.Data...)
		if page.Offset == "" && page.Next == "" {
			return all, nil
		}
		if page.Offset == "" || seen[page.Offset] || len(seen) >= 100 {
			return nil, errAdmin
		}
		seen[page.Offset] = true
		query = "?size=100&offset=" + url.QueryEscape(page.Offset)
	}
}

// BOXER_KONG_PROBES is an explicit opt-in for isolated proxy roots only.
// Admin credentials never accompany these requests.
func (a admin) probe(ctx context.Context, in Input) string {
	raw := strings.TrimSpace(os.Getenv("BOXER_KONG_PROBES"))
	if raw == "" {
		return "UNKNOWN"
	}
	roots := strings.Split(raw, ",")
	// One deadline for all nodes and rounds, including slow HTTP requests.
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	status := "UNKNOWN"
	for ctx.Err() == nil {
		status = a.probeOnce(ctx, in, roots)
		if status == "ACTIVE" || status == "DISABLED" {
			return status
		}
		select {
		case <-ctx.Done():
			return status
		case <-time.After(time.Second):
		}
	}
	return status
}

// Require fresh evidence from every node in the same round.
func (a admin) probeOnce(ctx context.Context, in Input, roots []string) string {
	nodes := make([]Observation, len(roots))
	seen := map[string]bool{}
	matched, stale := 0, false
	for i, raw := range roots {
		n := &nodes[i]
		n.Node = i + 1
		n.Status = "UNKNOWN"
		root, err := rootURL(raw)
		// A prefixed URL could prove a 404 on a different path.
		if err != nil || seen[root] || ctx.Err() != nil || in.Disable && strings.Contains(strings.SplitN(root, "://", 2)[1], "/") {
			continue
		}
		seen[root] = true
		n.ObservedAt = time.Now().UTC()
		req, err := http.NewRequestWithContext(ctx, "GET", root+strings.ReplaceAll(in.Path, "{id}", "C001"), nil)
		if err != nil {
			continue
		}
		req.Host = in.Host
		req.Header.Set("Cache-Control", "no-cache, no-store")
		resp, err := a.client.Do(req)
		if err != nil {
			continue
		}
		n.record(resp, in)
		resp.Body.Close()
		switch n.Status {
		case "MATCH", "ISOLATED":
			matched++
		case "STALE":
			stale = true
		}
	}
	if in.Evidence != nil {
		*in.Evidence = nodes
	}
	if len(nodes) > 0 && matched == len(nodes) && ctx.Err() == nil {
		if in.Disable {
			return "DISABLED"
		}
		return "ACTIVE"
	}
	if !in.Disable && (matched > 0 || stale) {
		return "PARTIAL"
	}
	return "UNKNOWN"
}
