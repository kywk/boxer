package contracts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"
)

const maxBody = 2_000_000

// A fresh transport policy prevents ambient proxies, cookies and redirects.
var gatewayClient = &http.Client{
	Transport:     &http.Transport{DisableCompression: true, DisableKeepAlives: true},
	Timeout:       3 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// NewHandler binds a validated plan. The caller owns host routing and authentication.
func NewHandler(input Plan) (http.Handler, error) {
	p, err := compile(input)
	if err != nil {
		return nil, err
	}
	key := runtimeKey()
	for _, step := range p.Steps {
		if step.NestedFlowID != "" && key == nil {
			return nil, UnsupportedCapability
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		b, ok := incomingBudget(r.Header, p.FlowID, key, time.Now())
		if !ok {
			failure(w, 400, "BOXER_INVALID_INPUT")
			return
		}
		ctx, cancel := context.WithDeadline(r.Context(), b.deadline)
		defer cancel()
		body := p.Response.Body
		if p.main != nil {
			if r.Method != "GET" {
				failure(w, 400, "BOXER_INVALID_INPUT")
				return
			}
			auth, err := authorize(p.Plan, r)
			if err != nil {
				failure(w, 500, "BOXER_INVALID_CONFIG")
				return
			}
			body, err = p.execute(ctx, r, auth, b, key)
			if err != nil {
				switch {
				case errors.Is(err, errInput):
					failure(w, 400, "BOXER_INVALID_INPUT")
				case timedOut(err) || errors.Is(err, context.Canceled):
					failure(w, 504, "BOXER_TIMEOUT")
				case errors.Is(err, errMapping):
					failure(w, 500, "BOXER_MAPPING_FAILED")
				case errors.Is(err, errLimit):
					failure(w, 500, "BOXER_LIMIT_EXCEEDED")
				default:
					failure(w, 502, "BOXER_UPSTREAM_FAILED")
				}
				return
			}
		}
		for k, v := range p.Response.Headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(p.Response.Status)
		switch p.Response.Status {
		case 204, 205, 304:
			return
		}
		w.Write(body)
	}), nil
}

func pathID(r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if id == "" {
		parts := strings.Split(r.URL.EscapedPath(), "/")
		if len(parts) != 4 || parts[0] != "" || parts[1] != "customers" || parts[3] != "overview" {
			return "", false
		}
		var err error
		id, err = url.PathUnescape(parts[2])
		if err != nil {
			return "", false
		}
	}
	return encodeID(id)
}

func encodeID(id string) (string, bool) {
	if len(id) == 0 || len(id) > 256 || !utf8.ValidString(id) || id == "." || id == ".." || strings.ContainsAny(id, "/%\\") {
		return "", false
	}
	const digits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c < 32 || c == 127 {
			return "", false
		}
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(digits[c>>4])
			b.WriteByte(digits[c&15])
		}
	}
	return b.String(), true
}

func fetch(ctx context.Context, target string, auth stepAuth, signature string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if auth.header != nil {
		req.Header = auth.header.Clone()
	}
	if auth.oauth != nil {
		token, err := auth.oauth.exchange(ctx)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if signature != "" {
		req.Header.Set(budgetHeader, signature)
	}
	res, err := auth.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 204 {
		return json.RawMessage("null"), nil
	}
	if res.StatusCode == 502 || res.StatusCode == 503 || res.StatusCode == 504 {
		return nil, errTransient
	}
	if res.ContentLength > maxBody {
		return nil, errBody
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return nil, InvalidPlan
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBody {
		return nil, errBody
	}
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, InvalidPlan
	}
	return data, nil
}

func timedOut(err error) bool {
	var timeout net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout()
}

func failure(w http.ResponseWriter, status int, code string) {
	var id [16]byte
	rand.Read(id[:])
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"requestId": hex.EncodeToString(id[:]), "code": code})
}
