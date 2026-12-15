package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func host(t *testing.T, p *pool, version string, opt *mcp.ClientOptions) *mcp.ClientSession {
	t.Helper()
	a, b := mcp.NewInMemoryTransports()
	ss, err := gateway(p).Connect(t.Context(), a, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ss.Close() })
	c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, opt)
	cs, err := c.Connect(t.Context(), b, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}
func doTool(t *testing.T, cs *mcp.ClientSession, name string, args string) *mcp.CallToolResult {
	t.Helper()
	r, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestStableContractAndNativeResults(t *testing.T) {
	for _, v := range []string{"2025-11-25", ""} {
		t.Run("host-"+v, func(t *testing.T) {
			a := fixture(t)
			a.Env["TEST_PUBLIC"] = "$" + "{LAZY_TEST_ALLOWED}"
			t.Setenv("LAZY_TEST_ALLOWED", "explicit")
			t.Setenv("LAZY_TEST_PRIVATE", "sensitive")
			p := setup(t, map[string]spec{"x": a})
			cs := host(t, p, v, nil)
			check := func() {
				tools, err := cs.ListTools(t.Context(), nil)
				if err != nil || len(tools.Tools) != 2 || tools.Tools[0].Name != "lazy_call" || tools.Tools[1].Name != "lazy_find" {
					t.Fatalf("%v %+v", err, tools)
				}
			}
			check()
			v := doTool(t, cs, "lazy_find", `{}`)
			if v.IsError || events(a) != "" {
				t.Fatal("startup touched backend")
			}
			if r := doTool(t, cs, "lazy_find", `{"query":"x/echo"}`); r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "inputSchema") {
				t.Fatal(r)
			}
			r := doTool(t, cs, "lazy_call", `{"id":"x/echo","arguments":{"large":9007199254740993,"text":"你好"}}`)
			raw, err := json.Marshal(r.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			for _, wanted := range []string{`"secretInherited":false`, `"env":"explicit"`, "9007199254740993", "你好"} {
				if !strings.Contains(string(raw), wanted) {
					t.Fatalf("missing %s in %s", wanted, raw)
				}
			}
			if r = doTool(t, cs, "lazy_call", `{"id":"x/fail"}`); !r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, "original error") {
				t.Fatal(r)
			}
			r = doTool(t, cs, "lazy_call", `{"id":"x/media"}`)
			if len(r.Content) != 3 || r.Content[0].(*mcp.ImageContent).Data[2] != 2 || r.Content[1].(*mcp.AudioContent).Data[0] != 9 || r.Content[2].(*mcp.ResourceLink).Name != "local" || r.Meta["test"] != "original" {
				t.Fatal(r)
			}
			check()
		})
	}
}
func TestProgressRemapped(t *testing.T) {
	p := setup(t, map[string]spec{"a": fixture(t)})
	inbox := make(chan *mcp.ProgressNotificationParams, 1)
	cs := host(t, p, "2025-11-25", &mcp.ClientOptions{
		ProgressNotificationHandler: func(ctx context.Context, r *mcp.ProgressNotificationClientRequest) { inbox <- r.Params },
	})
	params := &mcp.CallToolParams{Name: "lazy_call", Arguments: callArgs{ID: "a/progress"}}
	params.SetProgressToken("outer")
	v, err := cs.CallTool(t.Context(), params)
	if err != nil || v.IsError {
		t.Fatal(v, err)
	}
	select {
	case got := <-inbox:
		if got.ProgressToken != "outer" || got.Progress != 1 || got.Total != 2 {
			t.Fatal(got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("progress not forwarded")
	}
}

func TestInvalidInputsDoNotConnect(t *testing.T) {
	a := fixture(t)
	a.Allow = []string{"ping"}
	p := setup(t, map[string]spec{"x": a})
	cs := host(t, p, "2025-11-25", nil)
	for _, tc := range []struct{ name, args, code string }{
		{"lazy_call", `{}`, "BAD_INPUT"},
		{"lazy_call", `{"id":"x/ping","arguments":[]}`, "BAD_INPUT"},
		{"lazy_call", `{"id":"x/ping","arguments":null}`, "BAD_INPUT"},
		{"lazy_call", `{"id":"none/echo"}`, "UNKNOWN_SERVER"},
		{"lazy_call", `{"id":"x/echo"}`, "DENIED"},
		{"lazy_call", `{"id":"x/ping","cmd":"bad"}`, "BAD_INPUT"},
		{"lazy_find", `{"server":"x","query":"y/ping"}`, "BAD_INPUT"},
		{"lazy_find", `{"query":"x/private"}`, "DENIED"},
		{"lazy_find", `{"limit":31}`, "BAD_INPUT"},
		{"lazy_find", `{"offset":-1}`, "BAD_INPUT"},
		{"lazy_find", `{"refresh":true}`, "BAD_INPUT"},
		{"lazy_find", `{"server":"z"}`, "UNKNOWN_SERVER"},
		{"lazy_find", `{"tool":"echo"}`, "BAD_INPUT"},
	} {
		r := doTool(t, cs, tc.name, tc.args)
		if !r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, tc.code) {
			t.Fatalf("%s: %v", tc.args, r)
		}
	}
	if events(a) != "" {
		t.Fatal("started backend for rejected input")
	}
}
func TestHTTPAndSSE(t *testing.T) {
	for _, transport := range []string{"http", "sse"} {
		t.Run(transport, func(t *testing.T) {
			t.Setenv("LAZY_TEST_TOKEN", "fake-test-key")
			server := demoServer()
			get := func(*http.Request) *mcp.Server { return server }
			var handler http.Handler
			if transport == "sse" {
				handler = mcp.NewSSEHandler(get, nil)
			} else {
				handler = mcp.NewStreamableHTTPHandler(get, nil)
			}
			var requests atomic.Int32
			listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.Header.Get("Authorization") != "Bearer fake-test-key" {
					w.WriteHeader(401)
					return
				}
				handler.ServeHTTP(w, r)
			}))
			defer listener.Close()
			p := setup(t, map[string]spec{"r": {Type: transport, URL: listener.URL, Headers: map[string]string{"Authorization": "Bearer $" + "{LAZY_TEST_TOKEN}"}, StartupTimeout: "3s"}})
			defer p.close()
			find(t, p, findArgs{})
			if requests.Load() != 0 {
				t.Fatal("eager network")
			}
			r, e := p.call(t.Context(), callArgs{ID: "r/add", Arguments: json.RawMessage(`{"a":4,"b":5}`)}, nil)
			if e != nil || r.IsError || !strings.Contains(r.Content[0].(*mcp.TextContent).Text, `"sum":9`) {
				t.Fatal(r, e)
			}
			if requests.Load() == 0 {
				t.Fatal("no requests")
			}
		})
	}
}
func TestHTTPRedirectRefused(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer other.Close()
	first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 307) }))
	defer first.Close()
	p := setup(t, map[string]spec{"r": {URL: first.URL, Headers: map[string]string{"Authorization": "fake"}, StartupTimeout: "2s"}})
	_, e := p.find(t.Context(), findArgs{Server: "r"})
	if e == nil || leaked.Load() || strings.Contains(e.Error(), "fake") || strings.Contains(e.Error(), first.URL) {
		t.Fatal(e)
	}
}
func TestConfigValidation(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"mcpServers":{}}{}`, `{"mcpServers":{"a":{"command":"x","deny":["x"],"Deny":[]}}}`, `{"mcpServers":{"a":{}}}`,
		`{"mcpServers":{"a/b":{"command":"x"}}}`,
		`{"mcpServers":{"a":{"command":"x","url":"http://localhost"}}}`,
		`{"mcpServers":{"a":{"command":"x","callTimeout":"0s"}}}`,
		`{"mcpServers":{"a":{"command":"x","cacheTTL":"-1s"}}}`,
		`{"mcpServers":{"a":{"url":"https://user@localhost"}}}`,
		`{"mcpServers":{"a":{"url":"file:///local"}}}`,
		`{"mcpServers":{"a":{"url":"https://example.test","headers":{"Host":"bad"}}}}`,
		`{"mcpServers":{"a":{"url":"https://example.test","headers":{"X-Test":"foo\r\nbar"}}}}`,
		`{"mcpServers":{"a":{"command":"x","denie":["typo"]}}}`,
	} {
		if _, err := parseConfig([]byte(raw), "c", "d"); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	raw := []byte("\ufeff" + `{"mcpServers":{"a":{"command":"x","allow":[]},"off":{"enabled":false}}}`)
	cfg, err := parseConfig(raw, "a", "b")
	if err != nil || len(cfg) != 1 || cfg["a"].permits("any") {
		t.Fatal(cfg, err)
	}
}
func TestMissingEnvAndBadCommandDoNotBreakOtherServers(t *testing.T) {
	a, b := fixture(t), fixture(t)
	a.Env["KEY"] = "$" + "{LAZY_TEST_DOES_NOT_EXIST_93216}"
	p := setup(t, map[string]spec{"a": a, "b": b, "gone": {Command: filepath.Join(t.TempDir(), "does-not-exist.exe")}})
	_, e := p.call(t.Context(), callArgs{ID: "a/echo"}, nil)
	assertCode(t, e, "MISSING_ENV")
	_, e = p.call(t.Context(), callArgs{ID: "gone/echo"}, nil)
	assertCode(t, e, "CONNECT_FAILED")
	if events(a) != "" {
		t.Fatal("started unavailable service")
	}
	call(t, p, "b/echo")
}
func TestInitNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "中文 路径", "server.json")
	if err := initConfig(path, "demo"); err != nil {
		t.Fatal(err)
	}
	if err := initConfig(path, "different"); !os.IsExist(err) {
		t.Fatalf("want already exists: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || strings.Contains(string(raw), "different") {
		t.Fatal(err)
	}
}

func BenchmarkIndexedLookup(b *testing.B) {
	path := filepath.Join(b.TempDir(), "config.json")
	srv := map[string]spec{}
	for i := range 20 {
		srv[fmt.Sprintf("svc-%02d", i)] = spec{Command: "unused"}
	}
	raw, _ := json.Marshal(config{Servers: srv})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		b.Fatal(err)
	}
	p := newPool(path, "")
	defer p.close()
	all, err := p.load()
	if err != nil {
		b.Fatal(err)
	}
	for _, s := range all {
		c := &catalog{Indexed: time.Now()}
		for i := range 100 {
			c.Tools = append(c.Tools, &mcp.Tool{Name: fmt.Sprintf("tool_%03d", i), Description: "Search a local collection of articles.", InputSchema: map[string]any{"type": "object"}})
		}
		if err := c.prepare(s.t); err != nil {
			b.Fatal(err)
		}
		s.index.Store(c)
	}
	b.ResetTimer()
	for b.Loop() {
		res, e := p.find(b.Context(), findArgs{Query: "tool_037"})
		if e != nil || res.Total != 20 {
			b.Fatal(e, res)
		}
	}
}

func TestDeferredIndexAndExternalRefresh(t *testing.T) {
	a := fixture(t)
	p := setup(t, map[string]spec{"a": a})
	v := find(t, p, findArgs{})
	if v.Unindexed != 1 {
		t.Fatal(v)
	}
	other := newPool(p.path, p.cache)
	defer other.close()
	find(t, other, findArgs{Server: "a"})
	third := newPool(p.path, p.cache)
	defer third.close()
	servers, err := third.load()
	if err != nil || servers["a"].index.Load() != nil {
		t.Fatal("read index at startup", err)
	}
	if find(t, third, findArgs{Query: "echo"}).Definition == nil {
		t.Fatal("missing cache")
	}
	p.current["a"].nextCheck.Store(0)
	if find(t, p, findArgs{Query: "echo"}).Definition == nil {
		t.Fatal("running pool did not see external cache")
	}
	if strings.Count(events(a), "start\n") != 1 {
		t.Fatal(events(a))
	}
}

func TestListChangedDoesNotResurrectAfterClose(t *testing.T) {
	a := fixture(t)
	p := setup(t, map[string]spec{"a": a})
	call(t, p, "a/change")
	b := p.current["a"]
	eventually(t, func() bool { return b.fresh() == nil })
	p.close()
	if b.t.readCache() != nil {
		t.Fatal("invalidated index persisted across restart")
	}
}

func TestCacheCannotAuthorizeInvocation(t *testing.T) {
	a := fixture(t)
	p := setup(t, map[string]spec{"a": a})
	all, err := p.load()
	if err != nil {
		t.Fatal(err)
	}
	forged := &catalog{Indexed: time.Now(), Tools: []*mcp.Tool{{Name: "made_up", InputSchema: map[string]any{"type": "object"}}}}
	if err := all["a"].t.save(forged); err != nil {
		t.Fatal(err)
	}
	find(t, p, findArgs{Query: "a/made_up"})
	_, f := p.call(t.Context(), callArgs{ID: "a/made_up"}, nil)
	assertCode(t, f, "UNKNOWN_TOOL")
	if events(a) != "start\n" {
		t.Fatal(events(a))
	}
}

func TestCheckAndIndex(t *testing.T) {
	a, b := fixture(t), fixture(t)
	p := setup(t, map[string]spec{"a": a, "b": b})
	all, err := p.load()
	if err != nil {
		t.Fatal(err)
	}
	if err := check(all); err != nil {
		t.Fatal(err)
	}
	if err := buildIndex(t.Context(), all, []string{"a", "unknown"}, false); err == nil {
		t.Fatal("expected unknown server error")
	}
	if err := buildIndex(t.Context(), all, nil, false); err == nil {
		t.Fatal("expected explicit target")
	}
	if events(a) != "" || events(b) != "" {
		t.Fatal("check or invalid index started servers")
	}
	if err := buildIndex(t.Context(), all, nil, true); err != nil {
		t.Fatal(err)
	}
	if events(a) != "start\n" || events(b) != "start\n" {
		t.Fatal(events(a), events(b))
	}
}
