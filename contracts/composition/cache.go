package composition

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// CacheConfig belongs to the environment. Identity comes from the trusted host.
type CacheConfig struct {
	Backend, Address string
	SharedGroup      string `yaml:"sharedGroup"`
	MaxEntries       int    `yaml:"maxEntries"`
	Public           bool
}

func (c CacheConfig) valid(allow func(string, string) bool) bool {
	switch c.Backend {
	case "", "local":
		return c.SharedGroup == "" && c.Address == "" && c.MaxEntries >= 0 && c.MaxEntries <= 1024
	case "redis":
		host, port, err := net.SplitHostPort(c.Address)
		p, e := strconv.ParseUint(port, 10, 16)
		return (c.SharedGroup == "" || identifier.MatchString(c.SharedGroup)) && c.MaxEntries == 0 && err == nil && host != "" && e == nil && p != 0 && !strings.ContainsAny(c.Address, "/@?# \r\n") && allow != nil && allow("redis", "redis://"+c.Address)
	}
	return false
}

type identityKey struct{}

// WithCacheIdentity attaches an authenticated, tenant-qualified subject.
func WithCacheIdentity(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}

type cacheEntry struct {
	data    []byte
	expires time.Time
}
type localCache struct {
	sync.Mutex
	entries map[string]cacheEntry
	bytes   int
}

const maxValue = 2 << 20

func (c *localCache) apply(op, key string, data []byte, ttl time.Duration, limit int) []byte {
	c.Lock()
	defer c.Unlock()
	now := time.Now()
	remove := func(k string) {
		c.bytes -= len(c.entries[k].data)
		delete(c.entries, k)
	}
	if op == "get" {
		entry := c.entries[key]
		if now.Before(entry.expires) {
			return entry.data
		}
		remove(key)
		return nil
	}
	remove(key)
	if op == "set" {
		if c.entries == nil {
			c.entries = make(map[string]cacheEntry)
		}
		for len(c.entries) >= limit || c.bytes+len(data) > 16<<20 {
			var victim string
			for k, v := range c.entries {
				if victim == "" || v.expires.Before(c.entries[victim].expires) {
					victim = k
				}
			}
			remove(victim)
		}
		c.entries[key] = cacheEntry{data, now.Add(ttl)}
		c.bytes += len(data)
	}
	return nil
}

func (p *plan) cacheKey(id string, key any) (string, error) {
	flow := p.name
	if p.cache.SharedGroup != "" {
		flow = ""
	}
	scope, err := json.Marshal([]any{p.environment, p.workspace, flow, p.cache.SharedGroup, p.cache.Public, id, key})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("boxer:v1:%x", sha256.Sum256(scope)), nil
}

// Decode integers without routing them through float64 (notably IDs above 2^53).
func cacheNumbers(value any) (any, error) {
	var err error
	switch v := value.(type) {
	case json.Number:
		if i, e := strconv.Atoi(v.String()); e == nil {
			return i, nil
		}
		if strings.ContainsAny(v.String(), ".eE") {
			return v.Float64()
		}
		if i, e := v.Int64(); e == nil {
			return i, nil
		}
		return strconv.ParseUint(v.String(), 10, 64)
	case map[string]any:
		for k, item := range v {
			v[k], err = cacheNumbers(item)
			if err != nil {
				return nil, err
			}
		}
	case []any:
		for i, item := range v {
			v[i], err = cacheNumbers(item)
			if err != nil {
				return nil, err
			}
		}
	}
	return value, nil
}

func (r *execution) cacheNode(n Node, in map[string]any) (any, error) {
	cfg := r.p.cache
	id, _ := r.ctx.Value(identityKey{}).(string)
	if cfg.Public {
		id = ""
	}
	key := in["key"]
	out := map[string]any{"hit": false, "value": nil, "error": nil}
	failure := &Failure{Code: "CACHE", Category: "cache", Node: n.ID, Attempt: 1, Message: "cache operation failed"}
	fail := func() (any, error) {
		if cause := context.Cause(r.ctx); cause != nil {
			return nil, cause
		}
		if n.OnError == "fail" {
			return nil, failure
		}
		out["error"] = masked(failure)
		return out, nil
	}
	if _, ok := scalarKey(key); !ok || key == "" || !cfg.Public && strings.TrimSpace(id) == "" {
		return fail()
	}
	k, err := r.p.cacheKey(id, key)
	if err != nil {
		return fail()
	}

	ttl := time.Duration(cmp.Or(n.TTLMS, 60000)) * time.Millisecond
	var data []byte
	if n.Operation == "set" {
		data, err = json.Marshal(in["value"])
		if err != nil || len(data) > maxValue {
			return fail()
		}
	}
	if cause := context.Cause(r.ctx); cause != nil {
		return nil, cause
	}
	if cfg.Backend == "redis" && !r.mock {
		data, err = redisCommand(r.ctx, cfg.Address, n.Operation, k, data, ttl)
		if err != nil {
			return fail()
		}
	} else {
		data = r.local.apply(n.Operation, k, data, ttl, cmp.Or(cfg.MaxEntries, 128))
	}
	if data != nil {
		var value any
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		if dec.Decode(&value) != nil || dec.Decode(new(any)) != io.EOF {
			return fail()
		}
		value, err = cacheNumbers(value)
		if err != nil {
			return fail()
		}
		out["value"], out["hit"] = value, true
	}
	return out, nil
}

// One RESP2 command per connection. Bound both I/O time and reply size.
func redisCommand(parent context.Context, address, op, key string, data []byte, ttl time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	args := []string{"GET", key}
	switch op {
	case "delete":
		args[0] = "DEL"
	case "set":
		args = []string{"SET", key, string(data), "PX", strconv.FormatInt(ttl.Milliseconds(), 10)}
	}
	w := bufio.NewWriter(conn)
	fmt.Fprintf(w, "*%d\r\n", len(args))
	for _, s := range args {
		fmt.Fprintf(w, "$%d\r\n%s\r\n", len(s), s)
	}
	if err := w.Flush(); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(conn)
	line, err := reader.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	reply := string(line)
	if op == "set" && reply == "+OK\r\n" || op == "delete" && (reply == ":0\r\n" || reply == ":1\r\n") || op == "get" && reply == "$-1\r\n" {
		return nil, nil
	}
	invalid := errors.New("invalid Redis reply")
	if op != "get" || !strings.HasPrefix(reply, "$") || !strings.HasSuffix(reply, "\r\n") {
		return nil, invalid
	}
	size, err := strconv.Atoi(reply[1 : len(reply)-2])
	if err != nil || size < 0 || size > maxValue {
		return nil, invalid
	}
	buf := make([]byte, size+2)
	if _, err = io.ReadFull(reader, buf); err != nil || string(buf[size:]) != "\r\n" {
		return nil, invalid
	}
	return buf[:size], nil
}
