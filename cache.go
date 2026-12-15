package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchEntry struct {
	tool       *mcp.Tool
	name, text string
}

// A catalog contains only tool metadata. Never persist calls, responses or configuration.
type catalog struct {
	Indexed time.Time   `json:"indexed"`
	Tools   []*mcp.Tool `json:"tools"`
	byName  map[string]*mcp.Tool
	entries []searchEntry
}

func (c *catalog) prepare(t target) error {
	if c.Tools == nil || len(c.Tools) > maxTools || c.Indexed.IsZero() || c.Indexed.After(time.Now().Add(time.Minute)) {
		return errors.New("invalid catalog")
	}
	c.byName = make(map[string]*mcp.Tool, len(c.Tools))
	for _, tool := range c.Tools {
		if tool == nil || !t.permits(tool.Name) || tool.InputSchema == nil || c.byName[tool.Name] != nil {
			return errors.New("invalid or duplicate tool")
		}
		c.byName[tool.Name] = tool
	}
	slices.SortFunc(c.Tools, func(a, b *mcp.Tool) int { return strings.Compare(a.Name, b.Name) })
	c.entries = make([]searchEntry, 0, len(c.Tools))
	for _, tool := range c.Tools {
		c.entries = append(c.entries, searchEntry{tool: tool, name: strings.ToLower(tool.Name), text: strings.ToLower(tool.Title + " " + tool.Description)})
	}
	return nil
}

func (t target) readCache() *catalog {
	if t.cacheFile == "" {
		return nil
	}
	data, err := readLimited(t.cacheFile, catalogLimit)
	if err != nil {
		return nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var c catalog
	if d.Decode(&c) != nil || !json.Valid(data) || c.prepare(t) != nil || time.Since(c.Indexed) > t.ttl {
		return nil
	}
	return &c
}

func (t target) save(c *catalog) error {
	if t.cacheFile == "" {
		return nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if len(b) > catalogLimit {
		return errors.New("catalog too large")
	}
	dir := filepath.Dir(t.cacheFile)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".index-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), t.cacheFile)
}

// Load metadata on the first search, never on the host handshake or direct call.
// While disconnected, also pick up newer indexes built by another CLI process.
func (b *backend) syncCache() {
	if b.t.cacheFile == "" || b.live.Load() != nil || b.busy.Load() || b.retired.Load() {
		return
	}
	now := time.Now()
	prev := b.nextCheck.Load()
	if prev > now.UnixNano() || !b.nextCheck.CompareAndSwap(prev, now.Add(time.Second).UnixNano()) {
		return
	}
	old := b.index.Load()
	info, err := os.Stat(b.t.cacheFile)
	if err != nil {
		return
	}
	stamp := info.ModTime().UnixNano()
	if old != nil && b.diskStamp.Load() == stamp {
		return
	}
	if c := b.t.readCache(); c != nil && (old == nil || c.Indexed.After(old.Indexed)) && b.live.Load() == nil {
		if b.index.CompareAndSwap(old, c) {
			b.diskStamp.Store(stamp)
		}
	}
}
