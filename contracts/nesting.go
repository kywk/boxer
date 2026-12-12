package contracts

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	budgetHeader    = "X-Boxer-Budget"
	nestingKeyEnv   = "BOXER_NESTING_KEY"
	childCalls      = 12
	grandchildCalls = 5
)

var flowUUID = regexp.MustCompile("^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$")

func approvedNestedTarget(root, id string) bool {
	gateway, err := origin(strings.TrimSpace(os.Getenv("BOXER_GATEWAY_URL")))
	return os.Getenv("BOXER_NESTING_ENABLED") == "1" && err == nil && root == gateway &&
		(strings.HasPrefix(root, "https://") || loopback.MatchString(root)) && flowUUID.MatchString(id)
}

func runtimeKey() []byte {
	if os.Getenv("BOXER_NESTING_ENABLED") != "1" {
		return nil
	}
	key := os.Getenv(nestingKeyEnv)
	if len(key) < 32 || strings.IndexFunc(key, func(r rune) bool { return r > 127 }) >= 0 {
		return nil
	}
	return []byte(key)
}

type budget struct {
	depth    int
	limit    int32
	deadline time.Time
}

func signedBudget(key []byte, flow string, b budget) string {
	payload := fmt.Sprintf("v1:%s:%d:%d:%d", flow, b.depth, b.limit, b.deadline.UnixMilli())
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(payload))
	return payload + ":" + hex.EncodeToString(mac.Sum(nil))
}

func incomingBudget(headers http.Header, flow string, key []byte, now time.Time) (budget, bool) {
	var raw string
	for name, values := range headers {
		if !strings.EqualFold(name, budgetHeader) {
			continue
		}
		if raw != "" || len(values) != 1 || values[0] == "" || len(values[0]) > 128 {
			return budget{}, false
		}
		raw = values[0]
	}
	if raw == "" {
		return budget{1, 30, now.Add(10 * time.Second)}, true
	}
	if key == nil || !flowUUID.MatchString(flow) {
		return budget{}, false
	}
	fields := strings.Split(raw, ":")
	if len(fields) != 6 || fields[0] != "v1" || fields[1] != flow {
		return budget{}, false
	}
	depth, err := strconv.Atoi(fields[2])
	if err != nil || (depth != 2 && depth != 3) {
		return budget{}, false
	}
	calls, err := strconv.Atoi(fields[3])
	if err != nil || calls < 1 || calls > childCalls || (depth == 3 && calls > grandchildCalls) {
		return budget{}, false
	}
	ms, err := strconv.ParseInt(fields[4], 10, 64)
	if err != nil || ms <= now.UnixMilli() || ms > now.Add(3*time.Second).UnixMilli() {
		return budget{}, false
	}
	b := budget{depth, int32(calls), time.UnixMilli(ms)}
	// Comparing the entire canonical encoding also rejects non-decimal or padded fields.
	return b, hmac.Equal([]byte(raw), []byte(signedBudget(key, flow, b)))
}
