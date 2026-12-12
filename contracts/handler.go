package contracts

import (
	"bytes"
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
	needsID := false
	for _, step := range p.Steps {
		needsID = needsID || strings.Contains(step.URL, "{id}")
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		body := p.Response.Body
		if len(p.Steps) > 0 {
			var id string
			if needsID {
				var ok bool
				id, ok = pathID(r)
				if !ok {
					failure(w, 400, "BOXER_INVALID_INPUT")
					return
				}
			}
			if r.Method != "GET" {
				failure(w, 400, "BOXER_INVALID_INPUT")
				return
			}
			headers, err := authorize(p, r)
			if err != nil {
				failure(w, 500, "BOXER_INVALID_CONFIG")
				return
			}
			outputs := make(map[string]json.RawMessage)
			for i, step := range p.Steps {
				data, err := fetch(ctx, strings.Replace(step.URL, "{id}", id, 1), headers[i])
				if err != nil {
					var timeout net.Error
					if errors.Is(err, context.DeadlineExceeded) || errors.As(err, &timeout) && timeout.Timeout() {
						failure(w, 504, "BOXER_TIMEOUT")
					} else {
						failure(w, 502, "BOXER_UPSTREAM_FAILED")
					}
					return
				}
				outputs["$"+step.ID] = data
			}
			body = mapResponse(p, outputs)
			if body == nil {
				failure(w, 500, "BOXER_MAPPING_FAILED")
				return
			}
			if ctx.Err() != nil {
				failure(w, 504, "BOXER_TIMEOUT")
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

func fetch(ctx context.Context, target string, headers http.Header) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if headers != nil {
		req.Header = headers
	}
	res, err := gatewayClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == 204 {
		return json.RawMessage("null"), nil
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 || res.ContentLength > maxBody {
		return nil, InvalidPlan
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBody || !utf8.Valid(data) || !json.Valid(data) {
		return nil, InvalidPlan
	}
	return data, nil
}

func mapResponse(p Plan, outputs map[string]json.RawMessage) json.RawMessage {
	fields, _ := p.mapping()
	result := make(map[string]json.RawMessage)
	size := 0
	// Decode each referenced object once, even for shared deep paths.
	decoded := map[string]any{}
	for key, ref := range fields {
		parts := strings.Split(ref, ".")
		name := parts[0]
		value := outputs[name]
		if len(parts) > 1 {
			node, ok := decoded[name]
			if !ok {
				dec := json.NewDecoder(bytes.NewReader(value))
				dec.UseNumber()
				if dec.Decode(&node) != nil {
					return nil
				}
				decoded[name] = node
			}
			for _, part := range parts[1:] {
				obj, _ := node.(map[string]any)
				node, ok = obj[part]
				if !ok {
					return nil
				}
			}
			var err error
			value, err = json.Marshal(node)
			if err != nil {
				return nil
			}
		}
		size += len(value)
		if value == nil || size > 2*maxBody {
			return nil
		}
		if p.Response.Body[0] == '"' {
			return value
		}
		result[key] = value
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return nil
	}
	return raw
}

func failure(w http.ResponseWriter, status int, code string) {
	var id [16]byte
	rand.Read(id[:])
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]string{"requestId": hex.EncodeToString(id[:]), "code": code})
}
