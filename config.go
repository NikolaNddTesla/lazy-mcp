package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	version      = "0.1.0"
	configLimit  = 4 << 20
	catalogLimit = 32 << 20
	maxTools     = 10000
)

type config struct {
	Servers map[string]spec `json:"mcpServers"`
}

type spec struct {
	Type           string            `json:"type,omitempty"`
	Description    string            `json:"description,omitempty"`
	Tags           []string          `json:"tags,omitempty"`
	Command        string            `json:"command,omitempty"`
	Args           []string          `json:"args,omitempty"`
	Cwd            string            `json:"cwd,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	URL            string            `json:"url,omitempty"`
	Headers        map[string]string `json:"headers,omitempty"`
	Enabled        *bool             `json:"enabled,omitempty"`
	Disabled       bool              `json:"disabled,omitempty"`
	Allow          []string          `json:"allow"`
	Deny           []string          `json:"deny,omitempty"`
	StartupTimeout string            `json:"startupTimeout,omitempty"`
	CallTimeout    string            `json:"callTimeout,omitempty"`
	IdleTimeout    string            `json:"idleTimeout,omitempty"`
	CacheTTL       string            `json:"cacheTTL,omitempty"`
}

// target is immutable once installed. Only its public name, tags and summary
// are exposed to the host.
type target struct {
	spec
	name, key, cacheFile     string
	startup, call, idle, ttl time.Duration
	missing                  string
}

var (
	identifier = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,63}$`)
	envName    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
	refPattern = regexp.MustCompile(`\$\{([a-zA-Z_][a-zA-Z0-9_]*)\}`)
	headerName = regexp.MustCompile(`^[a-zA-Z0-9-]+$`)
)

func readLimited(path string, size int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, size+1))
	if int64(len(b)) > size {
		return nil, errors.New("file exceeds size limit")
	}
	return b, err
}

func decode(b []byte, dest any) error {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err := d.Decode(dest); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected data after JSON value")
	}
	return nil
}

// Duplicate keys make permission rules ambiguous. Go's standard JSON decoder
// otherwise accepts the last value and matches struct fields case-insensitively.
func uniqueKeys(data []byte) error {
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})))
	d.UseNumber()
	var value func(int) error
	value = func(depth int) error {
		if depth > 32 {
			return errors.New("configuration nesting exceeds limit")
		}
		token, err := d.Token()
		if err != nil {
			return err
		}
		del, ok := token.(json.Delim)
		if !ok {
			return nil
		}
		seen := map[string]bool{}
		for d.More() {
			if del == '{' {
				k, err := d.Token()
				if err != nil {
					return err
				}
				key, ok := k.(string)
				if !ok {
					return errors.New("expected property name")
				}
				key = strings.ToLower(key)
				if seen[key] {
					return errors.New("duplicate property in configuration")
				}
				seen[key] = true
			}
			if err := value(depth + 1); err != nil {
				return err
			}
		}
		_, err = d.Token()
		return err
	}
	return value(0)
}

func parseConfig(data []byte, path, cache string) (map[string]target, error) {
	if err := uniqueKeys(data); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	var c config
	if err := decode(data, &c); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}
	if c.Servers == nil {
		return nil, errors.New("expected a JSON object with mcpServers")
	}
	out := make(map[string]target, len(c.Servers))
	for name, s := range c.Servers {
		if !identifier.MatchString(name) {
			return nil, errors.New("server names must match " + identifier.String())
		}
		if s.Disabled || (s.Enabled != nil && !*s.Enabled) {
			continue
		}
		t, err := newTarget(name, s, path, cache)
		if err != nil {
			return nil, fmt.Errorf("server %q: %w", name, err)
		}
		out[name] = t
	}
	return out, nil
}

func newTarget(name string, s spec, path, cache string) (target, error) {
	t := target{spec: s, name: name}
	if (s.Command == "") == (s.URL == "") {
		return t, errors.New("set exactly one of command or url")
	}
	if s.Type == "" {
		t.Type = "stdio"
		if s.URL != "" {
			t.Type = "http"
		}
	}
	switch t.Type {
	case "stdio":
		if s.Command == "" || strings.TrimSpace(s.Command) == "" || len(s.Headers) > 0 {
			return t, errors.New("stdio requires command and no headers")
		}
		if !filepath.IsAbs(s.Cwd) {
			t.Cwd = filepath.Join(filepath.Dir(path), s.Cwd)
		}
		if strings.ContainsAny(s.Command, `\/`) && !filepath.IsAbs(s.Command) {
			t.Command = filepath.Join(t.Cwd, s.Command)
		}
	case "http", "streamable-http", "sse":
		if len(s.Args) > 0 || s.Cwd != "" || len(s.Env) > 0 || s.URL == "" {
			return t, errors.New("HTTP and SSE require url, without args, cwd or env")
		}
		u, err := url.Parse(s.URL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.Fragment != "" {
			return t, errors.New("expected an http(s) URL without userinfo or fragment")
		}
		if t.Type == "streamable-http" {
			t.Type = "http"
		}
	default:
		return t, errors.New("type must be stdio, http, streamable-http or sse")
	}
	expand := func(value string) string {
		return refPattern.ReplaceAllStringFunc(value, func(ref string) string {
			key := ref[2 : len(ref)-1]
			v, ok := os.LookupEnv(key)
			if !ok && t.missing == "" {
				t.missing = key
			}
			return v
		})
	}
	t.Env = make(map[string]string)
	for k, v := range s.Env {
		if !envName.MatchString(k) {
			return t, errors.New("invalid environment variable name")
		}
		t.Env[k] = expand(v)
		if strings.ContainsRune(t.Env[k], 0) {
			return t, errors.New("invalid environment value")
		}
	}
	t.Headers = make(map[string]string)
	for k, v := range s.Headers {
		k = http.CanonicalHeaderKey(k)
		if !headerName.MatchString(k) || slices.Contains([]string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Content-Type", "Accept", "Mcp-Session-Id", "Mcp-Protocol-Version", "Proxy-Authorization"}, k) {
			return t, errors.New("invalid or reserved HTTP header")
		}
		if _, ok := t.Headers[k]; ok {
			return t, errors.New("duplicate HTTP header")
		}
		t.Headers[k] = expand(v)
		if strings.ContainsAny(t.Headers[k], "\x00\r\n") {
			return t, errors.New("invalid HTTP header value")
		}
	}
	for _, item := range []struct {
		name, value string
		fallback    time.Duration
		dst         *time.Duration
		zero        bool
	}{
		{"startupTimeout", s.StartupTimeout, 15 * time.Second, &t.startup, false},
		{"callTimeout", s.CallTimeout, 2 * time.Minute, &t.call, false},
		{"idleTimeout", s.IdleTimeout, 5 * time.Minute, &t.idle, true},
		{"cacheTTL", s.CacheTTL, 24 * time.Hour, &t.ttl, true},
	} {
		*item.dst = item.fallback
		if item.value == "" {
			continue
		}
		d, err := time.ParseDuration(item.value)
		if err != nil || d < 0 || (!item.zero && d == 0) {
			return t, fmt.Errorf("invalid %s duration", item.name)
		}
		*item.dst = d
	}
	// Canonicalized configuration separates servers, accounts and policy changes.
	encoded, err := json.Marshal([]any{"lazy-mcp-index-1", path, name, t.spec, t.missing})
	if err != nil {
		return t, err
	}
	t.key = fmt.Sprintf("%x", sha256.Sum256(encoded))
	if cache != "" && t.ttl > 0 && t.missing == "" {
		t.cacheFile = filepath.Join(cache, t.key+".json")
	}
	return t, nil
}

func (t target) permits(tool string) bool {
	return tool != "" && (t.Allow == nil || slices.Contains(t.Allow, tool)) && !slices.Contains(t.Deny, tool)
}
