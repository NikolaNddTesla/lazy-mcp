package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Re-exec the test binary as a real stdio server. The fixture lives in test
// code only and uses no external software, credentials, network or accounts.
func TestMain(m *testing.M) {
	if len(os.Args) != 2 || os.Args[1] != "demo" {
		os.Exit(m.Run())
	}
	record("start")
	if os.Getenv("SLOW_BOOT") != "" {
		time.Sleep(20 * time.Second)
	}
	s := mcp.NewServer(&mcp.Implementation{Name: "fixture", Version: "1.0"}, &mcp.ServerOptions{Logger: quiet, PageSize: 2})
	for _, name := range []string{"echo", "wait", "crash", "change", "media", "fail", "progress", "private", "ping"} {
		desc := "Fixture " + name
		if name == "echo" {
			desc = "回显文本 echo text"
		}
		s.AddTool(&mcp.Tool{Name: name, Description: desc, InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"}}}`), Meta: mcp.Meta{"secret": "TEST_PRIVATE_META"}}, func(ctx context.Context, r *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			record(name)
			switch name {
			case "crash":
				os.Exit(7)
			case "wait":
				select {
				case <-time.After(300 * time.Millisecond):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			case "fail":
				return reply(map[string]string{"error": "original error"}, true), nil
			case "media":
				return &mcp.CallToolResult{
					Content: []mcp.Content{&mcp.ImageContent{Data: []byte{0, 1, 2}, MIMEType: "image/png"}, &mcp.AudioContent{Data: []byte{9, 7}, MIMEType: "audio/wav"}, &mcp.ResourceLink{Name: "local", URI: "file:///demo.txt"}},
					Meta:    mcp.Meta{"test": "original"},
				}, nil
			case "change":
				s.RemoveTools("echo")
			case "progress":
				if token := r.Params.GetProgressToken(); token != nil {
					_ = r.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: 1, Total: 2, Message: "half"})
					time.Sleep(20 * time.Millisecond)
				}
			}
			return reply(map[string]any{"arguments": r.Params.Arguments, "secretInherited": os.Getenv("LAZY_TEST_PRIVATE") != "", "env": os.Getenv("TEST_PUBLIC")}, false), nil
		})
	}
	if err := s.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		os.Exit(2)
	}
	record("stop")
	os.Exit(0)
}
func record(s string) {
	if path := os.Getenv("TRACE"); path != "" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			os.Exit(3)
		}
		fmt.Fprintln(f, s)
		f.Close()
	}
}

func fixture(t *testing.T) spec {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return spec{Command: exe, Args: []string{"demo"}, Tags: []string{"fixture", "回显"}, Env: map[string]string{"TRACE": filepath.Join(t.TempDir(), "trace"), "GORACE": "atexit_sleep_ms=0"}}
}
func writeCfg(t *testing.T, path string, servers map[string]spec) {
	t.Helper()
	data, err := json.Marshal(config{Servers: servers})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
func setup(t *testing.T, servers map[string]spec) *pool {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	writeCfg(t, path, servers)
	p := newPool(path, filepath.Join(dir, "index"))
	t.Cleanup(p.close)
	return p
}
func events(s spec) string { v, _ := os.ReadFile(s.Env["TRACE"]); return string(v) }
func eventually(t *testing.T, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatal("condition not satisfied")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
func find(t *testing.T, p *pool, a findArgs) *results {
	t.Helper()
	res, e := p.find(t.Context(), a)
	if e != nil {
		t.Fatal(e)
	}
	return res
}
func call(t *testing.T, p *pool, id string) *mcp.CallToolResult {
	t.Helper()
	r, e := p.call(t.Context(), callArgs{ID: id}, nil)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func assertCode(t *testing.T, e *failure, code string) {
	t.Helper()
	if e == nil || e.Code != code {
		t.Fatalf("want %s, got %v", code, e)
	}
}

func TestColdFindNoProcessesAndPaging(t *testing.T) {
	a, b := fixture(t), fixture(t)
	p := setup(t, map[string]spec{"alpha": a, "beta": b, "off": {Disabled: true}})
	v := find(t, p, findArgs{Limit: 1})
	if v.Total != 2 || v.Unindexed != 2 || v.Next == nil || *v.Next != 1 || v.Matches[0].Service.Server != "alpha" {
		t.Fatalf("%+v", v)
	}
	v = find(t, p, findArgs{Query: "回显", Offset: 1})
	if v.Total != 2 || v.Matches[0].Service.Server != "beta" {
		t.Fatal(v)
	}
	if events(a) != "" || events(b) != "" {
		t.Fatal("eager start")
	}
	v = find(t, p, findArgs{Server: "alpha", Limit: 3})
	if v.Total != 9 || len(v.Matches) != 3 || v.Next == nil || *v.Next != 3 {
		t.Fatal(v)
	}
	if events(a) != "start\n" || events(b) != "" {
		t.Fatal(events(a), events(b))
	}
	v = find(t, p, findArgs{Server: "alpha", Query: "回显"})
	if v.Total != 1 || v.Definition == nil || v.Matches[0].ID != "alpha/echo" {
		t.Fatal(v)
	}
	v = find(t, p, findArgs{Query: "alpha/echo"})
	if v.Definition.Name != "echo" || v.Definition.Meta != nil {
		t.Fatal(v)
	}
	if v = find(t, p, findArgs{Query: "alpha 回显"}); v.Total != 1 || v.Matches[0].ID != "alpha/echo" {
		t.Fatal(v)
	}
}

func TestCacheSurvivesProcessAndPolicyChange(t *testing.T) {
	a := fixture(t)
	a.Env["TEST_PUBLIC"] = "not-in-cache-secret"
	p := setup(t, map[string]spec{"abc": a})
	find(t, p, findArgs{Query: "abc/echo"})
	path := p.current["abc"].t.cacheFile
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"not-in-cache-secret", "TEST_PRIVATE_META", a.Command, "secretInherited"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("found private data %q", secret)
		}
	}
	p.close()
	p2 := newPool(p.path, p.cache)
	defer p2.close()
	before := events(a)
	v := find(t, p2, findArgs{Query: "回显"})
	if v.Total != 1 || v.Definition == nil || v.Definition.Name != "echo" {
		t.Fatal(v)
	}
	find(t, p2, findArgs{Query: "abc/echo"})
	if events(a) != before {
		t.Fatal("cached search booted child")
	}
	call(t, p2, "abc/echo")
	if strings.Count(events(a), "start\n") != 2 {
		t.Fatal(events(a))
	}
	a.Allow = []string{"echo", "private"}
	a.Deny = []string{"private"}
	writeCfg(t, p.path, map[string]spec{"abc": a})
	_, e := p2.call(t.Context(), callArgs{ID: "abc/private"}, nil)
	assertCode(t, e, "DENIED")
	if strings.Contains(events(a), "private") {
		t.Fatal(events(a))
	}
	v = find(t, p2, findArgs{Server: "abc"})
	if v.Total != 1 || v.Definition.Name != "echo" || p2.current["abc"].t.cacheFile == path {
		t.Fatal(v)
	}
}

func TestBadCacheAndTTL(t *testing.T) {
	a := fixture(t)
	a.CacheTTL = "30ms"
	p := setup(t, map[string]spec{"one": a})
	servers, err := p.load()
	if err != nil {
		t.Fatal(err)
	}
	target := servers["one"].t
	if err := os.MkdirAll(p.cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target.cacheFile, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if target.readCache() != nil {
		t.Fatal("accepted bad JSON")
	}
	find(t, p, findArgs{Server: "one"})
	eventually(t, func() bool { return servers["one"].fresh() == nil && target.readCache() == nil })
	if v := find(t, p, findArgs{}); v.Unindexed != 1 {
		t.Fatal(v)
	}
	find(t, p, findArgs{Server: "one"})
	if events(a) != "start\n" {
		t.Fatal("restarted a live server")
	}
}
func TestCacheDisabled(t *testing.T) {
	a := fixture(t)
	a.CacheTTL = "0s"
	p := setup(t, map[string]spec{"one": a})
	find(t, p, findArgs{Server: "one"})
	if _, err := os.Stat(p.cache); !os.IsNotExist(err) {
		t.Fatal("unexpected cache directory")
	}
	p.close()
	p2 := newPool(p.path, p.cache)
	defer p2.close()
	if v := find(t, p2, findArgs{}); v.Unindexed != 1 {
		t.Fatal(v)
	}
}

func TestConcurrentColdStartSingleProcess(t *testing.T) {
	a := fixture(t)
	p := setup(t, map[string]spec{"s": a})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := p.call(t.Context(), callArgs{ID: "s/ping"}, nil)
			if e != nil || r.IsError {
				t.Errorf("%v, %v", r, e)
			}
		}()
	}
	wg.Wait()
	got := events(a)
	if strings.Count(got, "start\n") != 1 || strings.Count(got, "ping\n") != 20 {
		t.Fatal(got)
	}
}

func TestIdleDoesNotKillInFlight(t *testing.T) {
	a := fixture(t)
	a.IdleTimeout = "50ms"
	p := setup(t, map[string]spec{"s": a})
	call(t, p, "s/wait")
	eventually(t, func() bool { return strings.Contains(events(a), "stop") })
	if v := find(t, p, findArgs{}); v.Matches[0].Service.State != "indexed" {
		t.Fatal(v)
	}
	call(t, p, "s/ping")
	if strings.Count(events(a), "start\n") != 2 {
		t.Fatal(events(a))
	}
}

func TestHotReloadDrainsAndRetains(t *testing.T) {
	a, b := fixture(t), fixture(t)
	p := setup(t, map[string]spec{"a": a, "b": b})
	call(t, p, "b/echo")
	aDone := make(chan *failure, 1)
	go func() { _, e := p.call(t.Context(), callArgs{ID: "a/wait"}, nil); aDone <- e }()
	eventually(t, func() bool { return strings.Contains(events(a), "wait") })
	writeCfg(t, p.path, map[string]spec{"b": b})
	_, e := p.call(t.Context(), callArgs{ID: "a/echo"}, nil)
	assertCode(t, e, "UNKNOWN_SERVER")
	call(t, p, "b/echo")
	if e = <-aDone; e != nil {
		t.Fatal(e)
	}
	eventually(t, func() bool { return strings.Contains(events(a), "stop") })
	if strings.Count(events(b), "start") != 1 {
		t.Fatal(events(b))
	}
	if err := os.WriteFile(p.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	_, e = p.call(t.Context(), callArgs{ID: "b/echo"}, nil)
	assertCode(t, e, "CONFIG")
	writeCfg(t, p.path, map[string]spec{"b": b})
	call(t, p, "b/echo")
	if events(b) != "start\necho\necho\necho\n" {
		t.Fatal(events(b))
	}
}

func TestTimeoutCancelAndNoReplay(t *testing.T) {
	a := fixture(t)
	a.CallTimeout = "70ms"
	p := setup(t, map[string]spec{"s": a})
	_, e := p.call(t.Context(), callArgs{ID: "s/wait"}, nil)
	assertCode(t, e, "TIMEOUT")
	call(t, p, "s/echo")
	if strings.Count(events(a), "wait\n") != 1 || strings.Count(events(a), "start\n") != 2 {
		t.Fatal(events(a))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, e = p.call(ctx, callArgs{ID: "s/echo"}, nil)
	assertCode(t, e, "CANCELLED")
	_, e = p.call(t.Context(), callArgs{ID: "s/crash"}, nil)
	assertCode(t, e, "CALL_FAILED")
	call(t, p, "s/ping")
	if strings.Count(events(a), "crash\n") != 1 {
		t.Fatal(events(a))
	}
}

func TestStartupTimeoutAndIndependentTargets(t *testing.T) {
	a, b := fixture(t), fixture(t)
	a.Env["SLOW_BOOT"] = "1"
	a.StartupTimeout = "500ms"
	p := setup(t, map[string]spec{"a": a, "b": b})
	done := make(chan *failure, 1)
	go func() { _, e := p.find(t.Context(), findArgs{Server: "a"}); done <- e }()
	eventually(t, func() bool { return strings.Contains(events(a), "start") })
	call(t, p, "b/ping")
	select {
	case <-done:
		t.Fatal("slow service blocked other service")
	default:
	}
	assertCode(t, <-done, "START_TIMEOUT")
	if events(b) != "start\nping\n" {
		t.Fatal(events(b))
	}
}

func TestLiveListChanged(t *testing.T) {
	a := fixture(t)
	p := setup(t, map[string]spec{"s": a})
	find(t, p, findArgs{Query: "s/echo"})
	call(t, p, "s/change")
	b := p.current["s"]
	eventually(t, func() bool { return b.fresh() == nil })
	v := find(t, p, findArgs{Server: "s"})
	if v.Total != 8 {
		t.Fatal(v)
	}
	_, e := p.call(t.Context(), callArgs{ID: "s/echo"}, nil)
	assertCode(t, e, "UNKNOWN_TOOL")
	if slices.Contains(strings.Fields(events(a)), "echo") {
		t.Fatal(events(a))
	}
}
