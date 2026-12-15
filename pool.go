package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Every configuration generation is immutable. Reload swaps the map, retains
// unchanged connections and drains any in-flight calls on retired targets.
type pool struct {
	path, cache string
	root        context.Context
	stop        context.CancelFunc
	mu          sync.Mutex
	digest      [32]byte
	current     map[string]*backend
	closing     sync.WaitGroup
	starts      chan struct{}
}

func newPool(path, cache string) *pool {
	root, stop := context.WithCancel(context.Background())
	return &pool{path: path, cache: cache, root: root, stop: stop, starts: make(chan struct{}, 4)}
}

func (p *pool) load() (map[string]*backend, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.root.Err() != nil {
		return nil, context.Canceled
	}
	data, err := readLimited(p.path, configLimit)
	if err != nil {
		return nil, fmt.Errorf("cannot read config: %w", err)
	}
	digest := sha256.Sum256(data)
	if digest == p.digest && p.current != nil {
		return p.current, nil
	}
	specs, err := parseConfig(data, p.path, p.cache)
	if err != nil {
		return nil, err
	}
	next := make(map[string]*backend, len(specs))
	for name, t := range specs {
		if b := p.current[name]; b != nil && b.t.key == t.key {
			next[name] = b
		} else {
			b := &backend{t: t, p: p, gate: make(chan struct{}, 1)}
			next[name] = b
		}
	}
	for name, b := range p.current {
		if next[name] != b {
			p.retire(b)
		}
	}
	p.current = next
	p.digest = digest
	return next, nil
}

func (p *pool) retire(b *backend) {
	b.retired.Store(true)
	p.closing.Add(1)
	go func() {
		defer p.closing.Done()
		b.gate <- struct{}{}
		defer func() { <-b.gate }()
		if b.timer != nil {
			b.timer.Stop()
		}
		b.disconnect()
	}()
}
func (p *pool) close() {
	p.mu.Lock()
	p.stop()
	for _, b := range p.current {
		p.retire(b)
	}
	p.current = nil
	p.mu.Unlock()
	p.closing.Wait()
}

// Each backend has its own cancellable, one-at-a-time lane. Stateful tools
// cannot step on each other. Different backends can still run in parallel.
// Search never takes this lane, even during a slow start or a long tool call.
type backend struct {
	t                                    target
	p                                    *pool
	gate                                 chan struct{}
	retired, starting, busy, cacheFailed atomic.Bool
	starts, calls                        atomic.Uint64
	index                                atomic.Pointer[catalog]
	live                                 atomic.Pointer[session]
	last                                 atomic.Pointer[failure]
	nextCheck, diskStamp                 atomic.Int64
	// The fields below are accessed only while holding gate.
	timer      *time.Timer
	retryAfter time.Time
}

type failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (f *failure) Error() string     { return f.Code + ": " + f.Message }
func fail(code, msg string) *failure { return &failure{code, msg} }
func canceled(err error) *failure {
	if errors.Is(err, context.DeadlineExceeded) {
		return fail("TIMEOUT", "Operation timed out. Check the target state before repeating a call.")
	}
	return fail("CANCELLED", "Request was cancelled.")
}

func (b *backend) disconnect() {
	if s := b.live.Swap(nil); s != nil {
		_ = s.cs.Close()
		if s.dirty.Load() {
			b.invalidate()
		}
	}
}

func (b *backend) invalidate() {
	old := b.index.Swap(nil)
	if old == nil || b.t.cacheFile == "" {
		return
	}
	if disk := b.t.readCache(); disk != nil && !disk.Indexed.After(old.Indexed) {
		_ = os.Remove(b.t.cacheFile)
	}
}

func (b *backend) enter(ctx context.Context) *failure {
	queue, stop := context.WithTimeout(ctx, b.t.call)
	defer stop()
	select {
	case b.gate <- struct{}{}:
		if b.retired.Load() || b.p.root.Err() != nil {
			<-b.gate
			return fail("CONFIG_CHANGED", "Server configuration changed. Discover the tool again.")
		}
		if queue.Err() != nil {
			<-b.gate
			return canceled(queue.Err())
		}
		if b.timer != nil {
			b.timer.Stop()
			b.timer = nil
		}
		b.busy.Store(true)
		return nil
	case <-queue.Done():
		return canceled(queue.Err())
	case <-b.p.root.Done():
		return canceled(b.p.root.Err())
	}
}

func (b *backend) leave() {
	if b.t.idle > 0 && b.live.Load() != nil && !b.retired.Load() {
		// The timer's identity is checked under the gate, so a stale callback
		// cannot evict a connection that has already been reused.
		var timer *time.Timer
		timer = time.AfterFunc(b.t.idle, func() {
			b.gate <- struct{}{}
			defer func() { <-b.gate }()
			if b.timer == timer {
				b.timer = nil
				b.disconnect()
			}
		})
		b.timer = timer
	}
	b.busy.Store(false)
	<-b.gate
}

func (b *backend) fresh() *catalog {
	c := b.index.Load()
	if c == nil {
		return nil
	}
	if s := b.live.Load(); s != nil && s.dirty.Load() {
		return nil
	}
	if b.t.ttl > 0 && time.Since(c.Indexed) >= b.t.ttl {
		return nil
	}
	if b.t.ttl == 0 && b.live.Load() == nil {
		return nil
	}
	return c
}

// Must hold the gate. A cold start always re-lists tools before execution:
// neither the disk index nor tool descriptions authorize a call.
func (b *backend) prepare(ctx context.Context, force bool) (*session, *catalog, *failure) {
	if b.t.missing != "" {
		return nil, nil, fail("MISSING_ENV", "A required environment variable is missing. Run lazy-mcp check.")
	}
	s := b.live.Load()
	if s != nil && s.dead.Load() {
		b.disconnect()
		s = nil
	}
	if s != nil && !force {
		if c := b.fresh(); c != nil {
			return s, c, nil
		}
	}
	if !force && time.Now().Before(b.retryAfter) {
		if f := b.last.Load(); f != nil {
			return nil, nil, f
		}
	}
	ctx, cancel := context.WithTimeout(ctx, b.t.startup)
	defer cancel()
	select {
	case b.p.starts <- struct{}{}:
		defer func() { <-b.p.starts }()
	case <-ctx.Done():
		return nil, nil, canceled(ctx.Err())
	}
	b.starting.Store(true)
	defer b.starting.Store(false)
	var err error
	if s == nil {
		b.starts.Add(1)
		s, err = connect(ctx, b.t)
	}
	var c *catalog
	code := "CONNECT_FAILED"
	msg := "Cannot initialize server. Check the command, working directory, URL or credentials with lazy-mcp check."
	if err == nil {
		code = "INDEX_FAILED"
		msg = "Could not read the server's tool list. Check pagination, protocol and startupTimeout."
		c, err = s.list(ctx, b.t)
	}
	if err != nil {
		if s != nil {
			_ = s.cs.Close()
			b.invalidate()
		}
		b.live.Store(nil)
		if errors.Is(ctx.Err(), context.Canceled) {
			return nil, nil, canceled(ctx.Err())
		}
		f := fail(code, msg)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			f = fail("START_TIMEOUT", "Server startup or tool discovery timed out. Check startupTimeout.")
		}
		b.last.Store(f)
		b.retryAfter = time.Now().Add(time.Second)
		return nil, nil, f
	}
	b.retryAfter = time.Time{}
	b.last.Store(nil)
	b.live.Store(s)
	b.index.Store(c)
	b.cacheFailed.Store(b.t.save(c) != nil)
	if b.t.cacheFile != "" && !b.cacheFailed.Load() {
		if st, err := os.Stat(b.t.cacheFile); err == nil {
			b.diskStamp.Store(st.ModTime().UnixNano())
		}
	}
	return s, c, nil
}

func (b *backend) discover(ctx context.Context, refresh bool) (*catalog, *failure) {
	if !refresh {
		b.syncCache()
	}
	if c := b.fresh(); c != nil && !refresh {
		return c, nil
	}
	if e := b.enter(ctx); e != nil {
		return nil, e
	}
	defer b.leave()
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	unhook := context.AfterFunc(b.p.root, cancel)
	defer unhook()
	if c := b.fresh(); c != nil && !refresh {
		return c, nil
	}
	_, c, e := b.prepare(child, refresh)
	return c, e
}

func (b *backend) invoke(ctx context.Context, name string, args json.RawMessage, progress *progressSink) (*mcp.CallToolResult, *failure) {
	if !b.t.permits(name) {
		return nil, fail("DENIED", "Tool not permitted by the local configuration.")
	}
	if e := b.enter(ctx); e != nil {
		return nil, e
	}
	defer b.leave()
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	unhook := context.AfterFunc(b.p.root, cancel)
	defer unhook()
	s, c, e := b.prepare(child, false)
	if e != nil {
		return nil, e
	}
	if c.byName[name] == nil {
		return nil, fail("UNKNOWN_TOOL", "Tool not found. Use lazy_find with server and refresh=true.")
	}
	call, stop := context.WithTimeout(child, b.t.call)
	defer stop()
	params := &mcp.CallToolParams{Name: name, Arguments: args}
	if progress != nil {
		s.progress.Store(progress)
		defer s.progress.Store(nil)
		params.SetProgressToken(progress.token)
	}
	b.calls.Add(1)
	result, err := s.cs.CallTool(call, params)
	if err != nil {
		// The dispatch may already have had side effects. Never replay it.
		if call.Err() != nil || s.dead.Load() || errors.Is(err, mcp.ErrConnectionClosed) {
			b.disconnect()
		}
		if call.Err() != nil {
			return nil, canceled(call.Err())
		}
		return nil, fail("CALL_FAILED", "Downstream protocol or connection error. Outcome may be unknown. Check state before retrying.")
	}
	return result, nil
}

type status struct {
	Server      string   `json:"server"`
	State       string   `json:"state"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Tools       *int     `json:"tools,omitempty"`
	Starts      uint64   `json:"starts,omitempty"`
	Calls       uint64   `json:"calls,omitempty"`
	Problem     string   `json:"problem,omitempty"`
}

func (b *backend) status() status {
	b.syncCache()
	v := status{Server: b.t.name, State: "cold", Description: short(b.t.Description, 160), Tags: b.t.Tags, Starts: b.starts.Load(), Calls: b.calls.Load()}
	if c := b.fresh(); c != nil {
		v.State = "indexed"
		v.Tools = new(int)
		*v.Tools = len(c.Tools)
	}
	if f := b.last.Load(); f != nil {
		v.Problem = f.Code
	}
	if b.cacheFailed.Load() {
		v.Problem = "CACHE_WRITE_FAILED"
	}
	if b.t.missing != "" {
		v.Problem = "MISSING_ENV"
	}
	if s := b.live.Load(); s != nil && !s.dead.Load() {
		v.State = "ready"
	}
	if b.busy.Load() {
		v.State = "busy"
	}
	if b.starting.Load() {
		v.State = "starting"
	}
	return v
}
