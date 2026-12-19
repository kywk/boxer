package composition

import (
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
)

func logID(headers map[string]string) string {
	if id := lowerHeaders(headers)["x-request-id"]; id != "" {
		return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))[:32]
	}
	var b [16]byte
	rand.Read(b[:])
	return fmt.Sprintf("%x", b)
}

func (r *execution) logNode(n Node, in map[string]any) map[string]any {
	fields := map[string]any{}
	for k := range in {
		fields[k] = "[REDACTED]"
	}
	if !r.mock {
		slog.InfoContext(r.ctx, "composition", "requestId", r.requestID(), "node", n.ID, "fields", fields)
	}
	return fields
}

var headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_\x60|~-]+$")

func (r *execution) handle(cause error) (Reply, error) {
	invalid := &Failure{Category: "flow", Code: "ON_ERROR", Message: "error handler failed"}
	result, err := RunJQ(r.ctx, r.p.flow.OnError.JQ, "single", map[string]any{"error": masked(cause)}, 1)
	obj, ok := result.(map[string]any)
	status, _ := obj["status"].(int)
	body, hasBody := obj["body"]
	if err != nil || !ok || !hasBody || status < 200 || status > 599 {
		return Reply{}, invalid
	}
	reply := Reply{Status: status, Body: body}
	if raw, exists := obj["headers"]; exists {
		h, ok := raw.(map[string]any)
		if !ok {
			return Reply{}, invalid
		}
		reply.Headers = make(map[string]string)
		for k, v := range h {
			s, ok := v.(string)
			name := http.CanonicalHeaderKey(k)
			_, duplicate := reply.Headers[name]
			if !ok || duplicate || !headerName.MatchString(k) || strings.ContainsAny(s, "\r\n\x00") {
				return Reply{}, invalid
			}
			switch name {
			case "Content-Length", "Transfer-Encoding", "Connection", "Upgrade", "Trailer":
				return Reply{}, invalid
			}
			reply.Headers[name] = s
		}
	}
	return reply, nil
}
