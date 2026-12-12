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
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
		defer cancel()
		w.Header().Set("Content-Type", "application/json")
		body := p.Response.Body
		if len(p.Steps) > 0 {
			id, ok := customerID(r)
			if !ok {
				failure(w, 400, "BOXER_INVALID_INPUT")
				return
			}
			outputs := make(map[string]json.RawMessage)
			for _, step := range p.Steps {
				data, err := fetch(ctx, strings.Replace(step.URL, "{id}", id, 1))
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

func customerID(r *http.Request) (string, bool) {
	parts := strings.Split(r.URL.EscapedPath(), "/")
	if r.Method != "GET" || len(parts) != 4 || parts[0] != "" || parts[1] != "customers" || parts[3] != "overview" {
		return "", false
	}
	id, err := url.PathUnescape(parts[2])
	if err != nil || len(id) == 0 || len(id) > 256 || !utf8.ValidString(id) || id == "." || id == ".." || strings.ContainsAny(id, "/%\\") {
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

func fetch(ctx context.Context, target string) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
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
	for key, ref := range fields {
		if ref == "$policies.items" && outputs[ref] == nil {
			var obj map[string]json.RawMessage
			if json.Unmarshal(outputs["$policies"], &obj) != nil {
				return nil
			}
			outputs[ref] = obj["items"]
		}
		value := outputs[ref]
		size += len(value)
		if value == nil || size > 2*maxBody {
			return nil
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
