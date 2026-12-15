package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const usage = `lazy-mcp — on-demand MCP tool gateway

  lazy-mcp [serve] [--config FILE]                 MCP over stdio (default)
  lazy-mcp init [--config FILE]                    Create a local demo config, never overwrite
  lazy-mcp client [--format json|codex]            Print client configuration
  lazy-mcp check                                   Validate without starting any service
  lazy-mcp index SERVER... | index --all           Build the local index without tool calls
  lazy-mcp find [--server NAME] [--refresh] [Q]    Explore services or tools
  lazy-mcp call SERVER/TOOL [JSON|-]               Call once; "-" reads a JSON object from stdin
  lazy-mcp version                                 Print version
  lazy-mcp demo                                    Run the bundled offline demo over stdio

All commands accept --config FILE after the command and before positional arguments.
Default: LAZY_MCP_CONFIG, then <user config directory>/lazy-mcp/config.json.
`

func defaultConfig() string {
	if path := os.Getenv("LAZY_MCP_CONFIG"); path != "" {
		return path
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "lazy-mcp", "config.json")
}
func defaultCache() string {
	if dir := os.Getenv("LAZY_MCP_CACHE"); dir != "" {
		return dir
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "lazy-mcp", "v1")
}
func printJSON(v any) error {
	e := json.NewEncoder(os.Stdout)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

func initConfig(path, exe string) error {
	sample := map[string]any{"mcpServers": map[string]any{"demo": map[string]any{
		"command": exe, "args": []string{"demo"}, "description": "Local examples: echo text and add numbers / 回显与加法",
		"tags": []string{"math", "计算", "echo", "回显"}, "idleTimeout": "30s",
	}}}
	data, err := json.MarshalIndent(sample, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		fmt.Println(path)
	}
	return err
}
func clientConfig(format, path, exe string) error {
	if format == "codex" {
		// JSON string escaping is also valid for these TOML basic strings.
		cmd, _ := json.Marshal(exe)
		file, _ := json.Marshal(path)
		fmt.Printf("[mcp_servers.lazy-mcp]\ncommand = %s\nargs = [\"serve\", \"--config\", %s]\n", cmd, file)
		return nil
	}
	if format != "json" {
		return errors.New("format must be json or codex")
	}
	return printJSON(map[string]any{"mcpServers": map[string]any{"lazy-mcp": map[string]any{
		"command": exe, "args": []string{"serve", "--config", path},
	}}})
}

func check(servers map[string]*backend) error {
	failed := false
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		b := servers[name]
		t := b.t
		problem := ""
		if t.missing != "" {
			problem = "missing environment variable " + t.missing
		} else if t.Type == "stdio" {
			if info, e := os.Stat(t.Cwd); e != nil || !info.IsDir() {
				problem = "working directory unavailable"
			} else if cmd, e := launchCommand(t); e != nil {
				problem = "check the executable, interpreter or recursive command"
			} else if info, e := os.Stat(cmd.Path); e != nil || info.IsDir() {
				problem = "executable not found"
			}
		}
		if problem != "" {
			failed = true
			fmt.Printf("%s [%s] ERROR %s\n", name, t.Type, problem)
			continue
		}
		st := b.status()
		fmt.Printf("%s [%s] ok (%s)\n", name, t.Type, st.State)
	}
	if failed {
		return errors.New("configuration check failed")
	}
	fmt.Printf("%d enabled server(s). No connections made.\n", len(servers))
	return nil
}

func buildIndex(ctx context.Context, servers map[string]*backend, args []string, all bool) error {
	if all && len(args) > 0 {
		return errors.New("use --all or server names")
	}
	if all {
		args = slices.Sorted(maps.Keys(servers))
	}
	if len(args) == 0 {
		return errors.New("specify server names or --all")
	}
	for _, name := range args {
		if servers[name] == nil {
			return fmt.Errorf("unknown or disabled server %q", name)
		}
	}
	var wg sync.WaitGroup
	slices.Sort(args)
	args = slices.Compact(args)
	messages := make([]string, len(args))
	for i, name := range args {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b := servers[name]
			if b.t.cacheFile == "" {
				messages[i] = "no cache available (check cacheTTL, env and cache path)"
				return
			}
			c, e := b.discover(ctx, true)
			if e != nil {
				messages[i] = e.Error()
				return
			}
			if b.cacheFailed.Load() {
				messages[i] = "cannot write cache"
				return
			}
			messages[i] = fmt.Sprintf("ok %d tools", len(c.Tools))
		}()
	}
	wg.Wait()
	failed := false
	for i, name := range args {
		fmt.Println(name, messages[i])
		if !strings.HasPrefix(messages[i], "ok ") {
			failed = true
		}
	}
	if failed {
		return errors.New("one or more indexes failed")
	}
	return nil
}

func run(ctx context.Context, args []string) error {
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		fmt.Println(version)
		return nil
	}
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "help":
		fmt.Print(usage)
		return nil
	case "version":
		fmt.Println(version)
		return nil
	case "demo":
		return demoServer().Run(ctx, &mcp.StdioTransport{})
	}
	flags := flag.NewFlagSet("lazy-mcp", flag.ContinueOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	config := flags.String("config", defaultConfig(), "configuration file")
	var format string
	var all bool
	var a findArgs
	switch command {
	case "client":
		flags.StringVar(&format, "format", "json", "json or codex")
	case "index":
		flags.BoolVar(&all, "all", false, "index all enabled services")
	case "find":
		flags.StringVar(&a.Server, "server", "", "one server")
		flags.BoolVar(&a.Refresh, "refresh", false, "refresh tool list")
		flags.IntVar(&a.Limit, "limit", 10, "result page size")
		flags.IntVar(&a.Offset, "offset", 0, "first result offset")
	case "serve", "check", "init", "call":
	default:
		return fmt.Errorf("unknown command %q; see lazy-mcp help", command)
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *config == "" {
		return errors.New("specify --config FILE")
	}
	path, err := filepath.Abs(*config)
	if err != nil {
		return err
	}
	if flags.NArg() > 0 && command != "index" && command != "call" && command != "find" {
		return errors.New("unexpected positional argument")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	switch command {
	case "init":
		return initConfig(path, exe)
	case "client":
		return clientConfig(format, path, exe)
	}
	p := newPool(path, defaultCache())
	defer p.close()
	servers, err := p.load()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("config missing at %s. Use lazy-mcp init or pass --config FILE", path)
		}
		return err
	}
	switch command {
	case "serve":
		return gateway(p).Run(ctx, &mcp.StdioTransport{})
	case "check":
		return check(servers)
	case "index":
		return buildIndex(ctx, servers, flags.Args(), all)
	case "find":
		a.Query = strings.Join(flags.Args(), " ")
		res, f := p.find(ctx, a)
		if f != nil {
			return f
		}
		return printJSON(res)
	case "call":
		if flags.NArg() < 1 || flags.NArg() > 2 {
			return errors.New("expected SERVER/TOOL [JSON|-]")
		}
		a := callArgs{ID: flags.Arg(0)}
		if flags.NArg() == 2 {
			if flags.Arg(1) == "-" {
				raw, err := io.ReadAll(io.LimitReader(os.Stdin, mcp.DefaultMaxLineLength+1))
				if err != nil || len(raw) == 0 || len(raw) > mcp.DefaultMaxLineLength {
					return errors.New("cannot read arguments or size out of range")
				}
				a.Arguments = raw
			} else {
				a.Arguments = json.RawMessage(flags.Arg(1))
			}
		}
		r, f := p.call(ctx, a, nil)
		if f != nil {
			return f
		}
		if err := printJSON(r); err != nil {
			return err
		}
		if r.IsError {
			return errors.New("downstream tool returned isError")
		}
		return nil
	}
	return nil
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "lazy-mcp:", err)
		os.Exit(1)
	}
}
