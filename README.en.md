# lazy-mcp

[简体中文](README.md) · [npm](https://www.npmjs.com/package/@nl4ever/lazy-mcp) · [Windows x64 ZIP](https://github.com/NikolaNddTesla/lazy-mcp/releases/download/v0.1.0/lazy-mcp-0.1.0-windows-amd64.zip)

**lazy-mcp is an MCP gateway that starts local programs and connects to remote servers on demand.** Configure one entry in your client. Your assistant uses `lazy_find` to discover tools and inspect their inputs, then `lazy_call` to run a tool.

## Why use lazy-mcp?

- **Avoid startup delays.** Some servers load local dependencies, verify credentials, or contact remote systems during initialization. Your client can connect to the gateway without waiting for every server to start or an unused endpoint to time out.
- **Use less context for tool definitions.** Clients that preload tool descriptions and input schemas only need two definitions from the gateway. Searches with multiple matching tools return summaries. A single match includes the full tool definition.
- **Release idle resources.** The gateway reuses connections within a session and closes them after five minutes of inactivity by default. You can set `idleTimeout` per server.
- **Control which tools are available.** Qualified names such as `notes/search` and `tickets/search` distinguish tools with the same name. Use `allow` and `deny` to limit access on each server.

For example, you can search local notes while disconnected from the company VPN. The gateway contacts the internal ticket server only to fetch its tool list or run one of its tools.

The client must support MCP over stdio. Downstream servers can use stdio, Streamable HTTP, or SSE. This gateway handles tools. Standalone resources, prompts, sampling, and interactive authorization flows are outside its scope.

## Install and try the local demo

**Include the `@nl4ever/` scope.** The unscoped npm package belongs to another project. Both expose a command called `lazy-mcp`. If you already have that command, check its location before installing.

The npm launcher requires Node.js 18+ and includes native executables for Windows, macOS, and Linux on x64 and ARM64. The version comes from the Go source for [v0.1.0](https://github.com/NikolaNddTesla/lazy-mcp/releases/tag/v0.1.0).

Run these commands in PowerShell, Bash, or zsh. The built-in demo runs locally without API keys.

```sh
npm install -g @nl4ever/lazy-mcp@0.1.0
lazy-mcp --version
lazy-mcp init
lazy-mcp check
lazy-mcp find --server demo
echo '{"a":17,"b":25}' | lazy-mcp call demo/add -
```

- `init` prints the new configuration path and refuses to overwrite an existing file. To keep a test separate, add `--config ./demo-only.json` after each subcommand, before positional arguments.
- On first use, `check` should show `demo [stdio] ok (cold)`. It opens no downstream connections.
- `find` lists `demo/add` and `demo/echo`. The last command reads JSON from stdin and returns `42` in `structuredContent.sum`.

For a quick version check, run `npx -y @nl4ever/lazy-mcp@0.1.0 --version`. For regular use, choose a stable install location. Both `init` and `client` record absolute paths. If PowerShell blocks scripts, use `npm.cmd`, `npx.cmd`, and `lazy-mcp.cmd`.

### Windows without Node.js

Download the Windows x64 ZIP from [Releases](https://github.com/NikolaNddTesla/lazy-mcp/releases/tag/v0.1.0), compare its SHA-256 with the published checksum, and extract it to a permanent folder. Double-click `setup.cmd` to create or reuse `config.json` and print client settings. You can verify the demo in PowerShell from that folder.

```powershell
.\lazy-mcp.exe find --config .\config.json --server demo
'{"a":17,"b":25}' | .\lazy-mcp.exe call --config .\config.json demo/add -
```

## Connect a client

`lazy-mcp client` only prints settings. The portable setup prints both formats for you.

| Client | What to do |
| --- | --- |
| JSON with `mcpServers` | Run `lazy-mcp client`. Merge its `lazy-mcp` entry into the existing `mcpServers` object. |
| Form-based client | Select stdio, copy `command`, and enter each item of `args` as a separate argument. |
| Codex | Run `lazy-mcp client --format codex`. Add or update the `[mcp_servers.lazy-mcp]` section in `config.toml`. |

Reload the client and ask your assistant to use both tools.

> Use lazy_find to list tools on the demo server. Then use lazy_call to run demo/add with a = 17 and b = 25. Show the actual tool result.

Check the tool history for `demo/add` and the result `42`.

## Add a server

Keep the gateway entry in the client's settings. Edit the separate `config.json` printed by `init` to add downstream servers. Copy a trusted service's launch settings into its `mcpServers` object alongside `demo`. Avoid adding the gateway itself as a downstream server.

For example, replace the path below with the entry point of an existing Node.js MCP server. The `allow` list limits this example to two read-only tool names. Choose names that exist on your server and verify what they do.

```json
{
  "mcpServers": {
    "notes": {
      "command": "node",
      "args": ["/path/to/notes-server.js"],
      "description": "Search and read team notes",
      "allow": ["search", "read"]
    }
  }
}
```

Run `lazy-mcp check`, then `lazy-mcp find --server notes`. The second command can execute the configured program. A remote server uses `url` in place of `command` and `args`. Streamable HTTP is the default for URLs. Legacy SSE requires `"type": "sse"`. Use `${NAME}` in `env` or `headers` values to reference credentials from the gateway process.

Once you have verified a migrated server through `lazy_call`, disable its original direct entry in the client to avoid duplicate connections and tool definitions.

## Tool reference

| Goal | Tool | Input |
| --- | --- | --- |
| List configured services | `lazy_find` | `{}` |
| Search local hints and indexes | `lazy_find` | `{"query":"echo"}` |
| Discover tools on one server | `lazy_find` | `{"server":"demo"}` |
| Inspect the full input schema | `lazy_find` | `{"query":"demo/add"}` |
| Invoke a tool | `lazy_call` | `{"id":"demo/add","arguments":{"a":17,"b":25}}` |
| Refresh a catalog | `lazy_find` | `{"server":"demo","refresh":true}` |

Listing services and searching by keyword use only local data. Selecting a server or a full tool ID uses a valid index when available. The first lookup may take longer if the gateway needs to connect. `lazy_call` still needs a live connection and forwards the tool result, so long responses can still take up context.

If you see `unindexed`, select a server by name to discover its tools. Running `lazy-mcp index demo` explicitly fetches a tool list without calling a business tool. After a timeout or lost connection, check the outcome before repeating a write.

Run `lazy-mcp help` for CLI usage. The default configuration is `%APPDATA%\lazy-mcp\config.json` on Windows, `~/Library/Application Support/lazy-mcp/config.json` on macOS, and `$XDG_CONFIG_HOME/lazy-mcp/config.json` or `~/.config/lazy-mcp/config.json` on Linux. An explicit `--config` overrides `LAZY_MCP_CONFIG` and the platform default.

To uninstall, first remove the client's gateway entry, then run `npm uninstall -g @nl4ever/lazy-mcp`. Keep or remove your configuration and indexes separately.

[Configuration reference in Chinese](docs/configuration.md) · [Build and test in Chinese](docs/development.md) · [Report an issue](https://github.com/NikolaNddTesla/lazy-mcp/issues)
