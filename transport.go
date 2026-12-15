package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))
var implementation = &mcp.Implementation{Name: "lazy-mcp", Version: version}

type session struct {
	cs       *mcp.ClientSession
	dirty    atomic.Bool
	dead     atomic.Bool
	progress atomic.Pointer[progressSink]
}
type progressSink struct {
	token any
	send  func(context.Context, *mcp.ProgressNotificationParams) error
}

// commandTransport uses SDK framing and graceful stdin shutdown. The OS guard
// follows the lifetime of the connection, including initialization failures.
type commandTransport struct{ cmd *exec.Cmd }
type guardedConnection struct {
	mcp.Connection
	release func()
	once    sync.Once
	err     error
}

func (c *guardedConnection) Close() error {
	c.once.Do(func() { c.err = c.Connection.Close(); c.release() })
	return c.err
}

func (t commandTransport) Connect(ctx context.Context) (mcp.Connection, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepareProcess(t.cmd)
	tr := &mcp.CommandTransport{Command: t.cmd, TerminateDuration: 500 * time.Millisecond}
	conn, err := tr.Connect(ctx)
	if err != nil {
		return nil, err
	}
	cleanup, err := guardProcess(t.cmd)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &guardedConnection{Connection: conn, release: cleanup}, nil
}

// Default to a minimal, usable OS environment. Opt in to individual credentials
// using env, e.g. {"SERVICE_KEY":"${SERVICE_KEY}"}.
func environment(extra map[string]string) []string {
	out := []string{}
	for _, k := range strings.Fields("PATH HOME USER LOGNAME SHELL LANG LC_ALL LC_CTYPE TZ TMPDIR TMP TEMP USERPROFILE HOMEDRIVE HOMEPATH SYSTEMROOT SYSTEMDRIVE WINDIR PATHEXT COMSPEC APPDATA LOCALAPPDATA PROGRAMDATA PROGRAMFILES PROGRAMFILES(X86) USERNAME XDG_CONFIG_HOME XDG_CACHE_HOME XDG_DATA_HOME XDG_RUNTIME_DIR SSL_CERT_FILE SSL_CERT_DIR") {
		if v, ok := os.LookupEnv(k); ok {
			out = append(out, k+"="+v)
		}
	}
	for k, v := range extra {
		out = append(out, k+"="+v)
	}
	return out
}

// Never concatenate a command line or implicitly invoke a shell. On Windows
// npm's bundled JS entry points avoid cmd.exe parsing of npx.cmd and npm.cmd.
func launchCommand(t target) (*exec.Cmd, error) {
	name, args := t.Command, t.Args
	if runtime.GOOS == "windows" {
		base := strings.TrimSuffix(strings.ToLower(filepath.Base(name)), ".cmd")
		if base == "npx" || base == "npm" {
			if p, err := exec.LookPath(name); err == nil && strings.EqualFold(filepath.Ext(p), ".cmd") {
				dir := filepath.Dir(p)
				js := filepath.Join(dir, "node_modules", "npm", "bin", base+"-cli.js")
				node := filepath.Join(dir, "node.exe")
				if _, err := os.Stat(js); err == nil {
					if _, e := os.Stat(node); e != nil {
						node = "node.exe"
					}
					name, args = node, append([]string{js}, args...)
				}
			}
		}
	}
	cmd := exec.Command(name, args...)
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(cmd.Path), ".exe") {
		return nil, errors.New("use a native .exe or a script interpreter")
	}
	// Refuse accidentally registering the proxy as a backend of itself.
	if self, e := os.Executable(); e == nil {
		a, ea := os.Stat(self)
		b, eb := os.Stat(cmd.Path)
		if ea == nil && eb == nil && os.SameFile(a, b) && (len(args) != 1 || args[0] != "demo") {
			return nil, errors.New("recursive command")
		}
	}
	cmd.Dir = t.Cwd
	cmd.Env = environment(t.Env)
	return cmd, nil
}

type headerTransport struct {
	origin  *url.URL
	headers map[string]string
	base    http.RoundTripper
}

func (h headerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !strings.EqualFold(req.URL.Scheme, h.origin.Scheme) || !strings.EqualFold(req.URL.Host, h.origin.Host) || req.URL.User != nil {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, errors.New("cross-origin MCP request refused")
	}
	r := req.Clone(req.Context())
	for k, v := range h.headers {
		r.Header.Set(k, v)
	}
	return h.base.RoundTrip(r)
}

func (t target) transport() (mcp.Transport, error) {
	if t.Type == "stdio" {
		cmd, err := launchCommand(t)
		if err != nil {
			return nil, err
		}
		return commandTransport{cmd}, nil
	}
	u, err := url.Parse(t.URL)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{
		Transport:     headerTransport{u, t.Headers, http.DefaultTransport},
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	if t.Type == "sse" {
		return &mcp.SSEClientTransport{Endpoint: t.URL, HTTPClient: hc}, nil
	}
	return &mcp.StreamableClientTransport{Endpoint: t.URL, HTTPClient: hc, MaxRetries: -1}, nil
}

func connect(ctx context.Context, t target) (*session, error) {
	tr, err := t.transport()
	if err != nil {
		return nil, err
	}
	s := &session{}
	client := mcp.NewClient(implementation, &mcp.ClientOptions{
		Capabilities:           &mcp.ClientCapabilities{},
		Logger:                 quiet,
		ToolListChangedHandler: func(_ context.Context, _ *mcp.ToolListChangedRequest) { s.dirty.Store(true) },
		ProgressNotificationHandler: func(ctx context.Context, r *mcp.ProgressNotificationClientRequest) {
			if dest := s.progress.Load(); dest != nil && r.Params != nil && r.Params.ProgressToken == dest.token {
				_ = dest.send(ctx, r.Params)
			}
		},
	})
	// Use a conventional initialize handshake for older stdio servers, too.
	s.cs, err = client.Connect(ctx, tr, &mcp.ClientSessionOptions{ProtocolVersion: "2025-11-25"})
	if err != nil {
		return nil, err
	}
	go func() { _ = s.cs.Wait(); s.dead.Store(true) }()
	return s, nil
}

func (s *session) list(ctx context.Context, t target) (*catalog, error) {
	s.dirty.Store(false)
	c := &catalog{Indexed: time.Now().UTC(), Tools: []*mcp.Tool{}}
	p := &mcp.ListToolsParams{}
	seen := map[string]bool{}
	total := 0
	for {
		page, err := s.cs.ListTools(ctx, p)
		if err != nil {
			return nil, err
		}
		total += len(page.Tools)
		if total > maxTools {
			return nil, fmt.Errorf("more than %d tools", maxTools)
		}
		for _, tool := range page.Tools {
			if tool != nil && t.permits(tool.Name) {
				// Keep public tool fields, never vendor-specific _meta or icons.
				c.Tools = append(c.Tools, &mcp.Tool{Name: tool.Name, Title: tool.Title, Description: tool.Description, InputSchema: tool.InputSchema, OutputSchema: tool.OutputSchema, Annotations: tool.Annotations})
			}
		}
		if page.NextCursor == "" {
			break
		}
		if seen[page.NextCursor] || len(seen) >= 1000 {
			return nil, errors.New("invalid pagination")
		}
		seen[page.NextCursor] = true
		p.Cursor = page.NextCursor
	}
	if err := c.prepare(t); err != nil {
		return nil, err
	}
	return c, nil
}
