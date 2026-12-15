package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type findArgs struct {
	Query   string `json:"query,omitempty"`
	Server  string `json:"server,omitempty"`
	Refresh bool   `json:"refresh,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Offset  int    `json:"offset,omitempty"`
}

type hit struct {
	ID       string   `json:"id,omitempty"`
	Summary  string   `json:"summary,omitempty"`
	Required []string `json:"required,omitempty"`
	Service  *status  `json:"service,omitempty"`
	rank     int
	tool     *mcp.Tool
}

type results struct {
	Total      int       `json:"total"`
	Next       *int      `json:"nextOffset,omitempty"`
	Unindexed  int       `json:"unindexed,omitempty"`
	Matches    []hit     `json:"matches"`
	Definition *mcp.Tool `json:"definition,omitempty"`
	Hint       string    `json:"hint,omitempty"`
}

func short(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > limit {
		return string([]rune(s)[:limit-1]) + "…"
	}
	return s
}

func terms(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

func required(schema any) []string {
	obj, _ := schema.(map[string]any)
	a, _ := obj["required"].([]any)
	var names []string
	for _, v := range a {
		if s, ok := v.(string); ok {
			names = append(names, short(s, 48))
		}
		if len(names) >= 10 {
			break
		}
	}
	return names
}

// Prefer exact names, then name fragments, descriptions and finally service hints.
// Matching raw substrings also works for Chinese without a language-specific index.
func score(q string, words []string, name, desc, hints string) int {
	if q == "" {
		return 1
	}
	if q == name {
		return 10000
	}
	if len(words) == 0 {
		return 0
	}
	n := 0
	for _, word := range words {
		switch {
		case strings.HasPrefix(name, word):
			n += 100
		case strings.Contains(name, word):
			n += 70
		case strings.Contains(desc, word):
			n += 30
		case strings.Contains(hints, word):
			n += 5
		default:
			return 0
		}
	}
	if n == 5*len(words) { // A service tag alone must not match every tool.
		return 0
	}
	return n
}
func splitID(id string) (string, string, bool) {
	name, tool, ok := strings.Cut(id, "/")
	return name, tool, ok && identifier.MatchString(name) && len(tool) > 0 && len(tool) <= 512 && !strings.ContainsAny(tool, " \r\n\t")
}

func (p *pool) find(ctx context.Context, a findArgs) (*results, *failure) {
	if a.Limit == 0 {
		a.Limit = 10
	}
	a.Query = strings.TrimSpace(a.Query)
	if a.Offset < 0 || a.Limit < 1 || a.Limit > 30 || utf8.RuneCountInString(a.Query) > 256 {
		return nil, fail("BAD_INPUT", "Use query <=256 characters, limit 1..30 and offset >=0.")
	}
	backends, err := p.load()
	if err != nil {
		return nil, fail("CONFIG", "Cannot load configuration. Run lazy-mcp check.")
	}
	exact := ""
	if svc, tool, ok := splitID(a.Query); ok {
		if a.Server != "" && svc != a.Server {
			return nil, fail("BAD_INPUT", "Conflicting server names.")
		}
		a.Server = svc
		exact = tool
	}
	if a.Refresh && a.Server == "" {
		return nil, fail("BAD_INPUT", "Refresh requires one server or an exact id.")
	}
	var selected *catalog
	if a.Server != "" {
		b := backends[a.Server]
		if b == nil {
			return nil, fail("UNKNOWN_SERVER", "Unknown or disabled server. Use lazy_find with no arguments.")
		}
		if exact != "" && !b.t.permits(exact) {
			return nil, fail("DENIED", "Tool not permitted by the local configuration.")
		}
		c, e := b.discover(ctx, a.Refresh)
		if e != nil {
			return nil, e
		}
		selected = c
		if exact != "" {
			tool := c.byName[exact]
			if tool == nil {
				return nil, fail("UNKNOWN_TOOL", "Tool not found. Set server and refresh=true to re-list tools.")
			}
			return &results{Total: 1, Matches: []hit{{ID: a.Query}}, Definition: tool}, nil
		}
	}
	q := strings.ToLower(a.Query)
	words := terms(q)
	hits := []hit{}
	result := &results{}
	for name, b := range backends {
		if ctx.Err() != nil {
			return nil, canceled(ctx.Err())
		}
		if a.Server != "" && a.Server != name {
			continue
		}
		info := b.status()
		c := selected
		if c == nil {
			c = b.fresh()
		}
		hints := strings.ToLower(strings.Join([]string{name, b.t.Description, strings.Join(b.t.Tags, " ")}, " "))
		if c == nil {
			result.Unindexed++
		}
		before := len(hits)
		if c != nil && (q != "" || a.Server != "") {
			for _, entry := range c.entries {
				tool := entry.tool
				sc := score(q, words, entry.name, entry.text, hints)
				if sc > 0 {
					hits = append(hits, hit{ID: name + "/" + tool.Name, rank: sc, tool: tool})
				}
			}
		}
		if a.Server == "" && before == len(hits) {
			if sc := score(q, words, strings.ToLower(name), hints, ""); sc > 0 {
				hits = append(hits, hit{Service: &info, rank: sc})
			}
		}
	}
	key := func(h hit) string {
		if h.Service != nil {
			return h.Service.Server
		}
		return h.ID
	}
	slices.SortFunc(hits, func(a, b hit) int {
		if a.rank != b.rank {
			return b.rank - a.rank
		}
		return strings.Compare(key(a), key(b))
	})
	result.Total = len(hits)
	start := min(a.Offset, len(hits))
	end := min(start+a.Limit, len(hits))
	if end < len(hits) {
		result.Next = &end
	}
	result.Matches = hits[start:end]
	for i, h := range result.Matches {
		if h.tool == nil {
			continue
		}
		if len(hits) == 1 {
			result.Definition = h.tool
			continue
		}
		result.Matches[i].Summary = short(h.tool.Description, 150)
		result.Matches[i].Required = required(h.tool.InputSchema)
	}
	if result.Total == 0 && a.Server == "" && len(backends) == 0 {
		result.Hint = "Add a server to mcpServers in the local config."
	} else if result.Unindexed > 0 {
		result.Hint = fmt.Sprintf("Select a service with server to index it. %d not indexed. Empty query lists services.", result.Unindexed)
	} else if result.Total == 0 {
		result.Hint = "Try fewer keywords or refresh a specific server."
	}
	return result, nil
}
