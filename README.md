# lazy-mcp

一个按需启动下游服务的 MCP 入口。客户端只看到 `lazy_find` 和 `lazy_call`。普通搜索使用本地索引，指定服务时才建立连接。可用于多个 stdio、Streamable HTTP 和 SSE 服务。上游客户端只需支持标准 stdio MCP。

基于 [MCP 官方 Go SDK](https://github.com/modelcontextprotocol/go-sdk/tree/v1.9.1) 构建。独立可执行文件无需安装 Go、Node.js 或 Python。下游程序仍需要各自的运行环境。

## 通过 npm 安装

**请使用 [`@nl4ever/lazy-mcp`](https://www.npmjs.com/package/@nl4ever/lazy-mcp)，保留 `@nl4ever/` 前缀。** npm 上不带前缀的 `lazy-mcp` 属于另一个项目。两个项目的命令同名，如果已安装其他版本，请先检查 PATH 中的 `lazy-mcp` 指向哪个程序，避免覆盖已有命令。

npm 版需要 Node.js 18 或更高版本，内置 Windows、Linux、macOS 各自的 x64 和 ARM64 程序。安装时无需 Go、Python 或安装脚本。版本号直接取自本项目的 Go 源码。

```sh
npm install -g @nl4ever/lazy-mcp@0.1.0
lazy-mcp --version
lazy-mcp init
lazy-mcp check
lazy-mcp find --server demo
echo '{"a":17,"b":25}' | lazy-mcp call demo/add -
lazy-mcp client
```

以上示例适用于 PowerShell、Bash 和 zsh。`init` 在用户配置目录创建演示文件并输出路径，已有文件会保留。加法示例应返回 `"sum": 42`。将 `lazy-mcp client` 生成的 JSON 合并到客户端配置。Codex 用户运行 `lazy-mcp client --format codex` 获取 TOML。

只查看版本可运行 `npx -y @nl4ever/lazy-mcp@0.1.0 --version`。`init` 和 `client` 会记录安装目录中原生程序的绝对路径，长期使用建议全局安装，避免依赖 npx 缓存。Windows PowerShell 如限制运行脚本，请使用 `npm.cmd`、`npx.cmd` 和 `lazy-mcp.cmd`。卸载前先移除客户端中的网关条目，再执行 `npm uninstall -g @nl4ever/lazy-mcp`，本地配置由用户自行保留或清理。

## Windows 快速体验

解压 Windows x64 ZIP，双击 `setup.cmd` 即可生成本地演示配置和客户端配置片段。它不会修改客户端。也可以打开 PowerShell，进入解压目录，执行以下命令。

```powershell
.\lazy-mcp.exe init --config .\config.json
.\lazy-mcp.exe check --config .\config.json
.\lazy-mcp.exe find --config .\config.json --server demo
'{"a":17,"b":25}' | .\lazy-mcp.exe call --config .\config.json demo/add -
.\lazy-mcp.exe client --config .\config.json
```

返回 `sum = 42` 即可。`init` 只创建新文件，再次执行会拒绝覆盖。演示配置写入程序的绝对路径，移动文件夹后需要同步更新。使用源码时可用 `go build -o bin/lazy-mcp.exe .` 编译，并进入 `bin` 目录执行以上命令。

## 接入客户端

把 `client` 输出的 `lazy-mcp` 项合并到客户端的 `mcpServers`。使用 `lazy-mcp client --format codex` 输出 TOML。Windows 便携版请改用 `.\lazy-mcp.exe client --format codex --config .\config.json`。已有其他服务时保留它们。不要把网关本身作为自己的下游。

不传 `--config` 时，先读 `LAZY_MCP_CONFIG`，再用系统的用户配置目录。Windows 默认为 `%APPDATA%\lazy-mcp\config.json`。命令行参数放在子命令之后、服务名或查询词之前。

## 两个工具

| 使用场景 | 工具 | 输入 | 连接行为 |
| --- | --- | --- | --- |
| 查看服务、状态与调用次数 | `lazy_find` | `{}` | 不连接 |
| 搜索服务标签和已索引工具 | `lazy_find` | `{"query":"回显"}` | 不连接 |
| 发现某个服务的工具 | `lazy_find` | `{"server":"demo"}` | 无有效缓存时只连接 demo |
| 取精确参数与返回结构 | `lazy_find` | `{"query":"demo/add"}` | 优先使用缓存 |
| 强制更新服务目录 | `lazy_find` | `{"server":"demo","refresh":true}` | 只连接或复用 demo |
| 执行工具 | `lazy_call` | `{"id":"demo/add","arguments":{"a":17,"b":25}}` | 首次执行重新核实工具，之后复用连接 |

`query` 可与 `server` 组合。结果仅有一个工具时会附完整的 `definition`，多项时只给简介和部分必填字段。`limit` 默认 10，范围 1–30。传入 `offset` 继续读取 `nextOffset`。服务条目用 `service.server`，工具条目用 `id`。`unindexed` 表示未建立有效索引的服务数，首次使用可从服务名、描述或标签进入。工具重名时通过 `服务名/工具名` 区分。

全局搜索不会为了匹配关键词遍历启动未索引的服务。需要提前可搜时，手动执行 `lazy-mcp index --config config.json demo`，或明确指定 `index --config config.json --all`。该命令会启动选定服务并请求工具清单，不调用业务工具。一个未连接的网关实例下一次查询时会检查其他进程生成的索引，每个服务至多每秒检查一次。

## 下游配置

编辑本地 JSON 后，下次请求会读取变化。以下路径和地址均为示例，请按实际环境替换。

```json
{
  "mcpServers": {
    "documents": {
      "command": "node",
      "args": ["./dist/server.js"],
      "cwd": "./documents",
      "description": "查找项目文档和笔记",
      "tags": ["文档", "search", "notes"],
      "env": { "SERVICE_TOKEN": "${SERVICE_TOKEN}" },
      "allow": ["search", "read"],
      "idleTimeout": "5m"
    },
    "remote": {
      "url": "https://example.org/mcp",
      "headers": { "Authorization": "Bearer ${API_TOKEN}" },
      "deny": ["delete"],
      "disabled": true
    }
  }
}
```

- `command` 和 `url` 二选一。`type` 可填写 `stdio`、`http`、`streamable-http` 或 `sse`。使用 `url` 时默认 Streamable HTTP，旧式 SSE 必须显式指定。`disabled: true` 或 `enabled: false` 会隐藏服务并阻止调用。
- 服务名使用 1–64 位英文字母、数字、下划线、点或连字符，首字符用字母、数字或下划线。配置拒绝重复键，大小写也算重复。`cwd` 相对配置文件，带路径的相对命令从 `cwd` 解析。Windows 推荐直接写可执行文件或解释器及参数。支持 Node 安装目录中的 `npm.cmd` 和 `npx.cmd`，不会隐式执行任意批处理。
- `env` 和 `headers` 支持 `${NAME}`。子进程默认只继承基本系统环境。缺少变量只影响对应服务。修改系统环境变量后需要重启网关进程。使用 `check` 查看缺项，不会输出变量值。HTTP 不自动跳转，不跨来源转发配置的请求头。
- `allow` 省略时允许全部，`[]` 拒绝全部。`deny` 优先。列表按下游工具原名精确匹配，发现和执行都检查。客户端对 `lazy_call` 的授权可能覆盖多个下游，敏感服务应配置明确的 `allow` 并保留人工确认。
- `startupTimeout` 默认 `15s`，用于连接及分页读取工具清单。`callTimeout` 默认 `2m`，等待同服务队列和实际执行各自受此上限约束。`idleTimeout` 默认 `5m`，`0s` 关闭空闲回收。服务依赖内存会话时可设置 `0s`。
- `cacheTTL` 默认 `24h`，`0s` 只在连接期保留内存索引。索引含工具描述和参数定义，可能含服务自己写入的示例或默认值。敏感服务建议关闭磁盘索引。缓存目录可用 `LAZY_MCP_CACHE` 指定，默认位于系统用户缓存目录的 `lazy-mcp/v1`。修改配置会切换缓存键，旧文件不会自动删除。
- 只信任自己审核过的配置。指定服务会执行本机程序或连接远程地址。不要把密码写入描述、标签、命令参数或 URL。工具返回内容和说明来自下游，处理时应视为外部数据。

## 运行行为和边界

- 同一服务串行执行，不同服务独立工作，最多同时建立 4 个连接或刷新清单。下游通过 `notifications/tools/list_changed` 使旧索引失效。再次选择服务即可获取最新定义。
- 修改配置时保留未变连接。已移除或被改写的服务等待在途请求完成后再关闭。配置暂时无效时拒绝新请求，修好后自动恢复。
- 首次调用以真实工具清单为准。透传文本、图片、音频、资源链接、结构化结果、进度和工具错误。超时或断线时不会自动重放业务调用。写操作失败时先检查实际结果。
- 网关聚焦 MCP 工具，并不代理独立的 prompts、resources、sampling 或交互式授权流程。下游使用 `2025-11-25` 初始化协商。每个客户端会话维护独立连接，磁盘索引可复用，进程之间不共享浏览器会话。
- 配置上限 4 MiB，索引文件上限 32 MiB，单服务最多读取 10,000 个工具。标准输入输出的单条消息受 SDK 默认 16 MiB 限制。

## 开发与验证

需 Go 1.25+。使用 Windows x64 打包脚本时需要 PowerShell 和本机 Go 工具链。

```powershell
go mod verify
go vet ./...
go test ./...
go test -race ./...
go test -run '^$' -bench . -benchmem ./...
.\scripts\package.ps1
```

竞态测试需要支持 cgo 的编译器。测试自带临时 stdio 服务和本机 HTTP、SSE 端点。可选的 `scripts/interop.mjs` 接受已安装 TypeScript MCP SDK 的 Node 服务入口和一个无参数、无副作用的工具名，分别执行直连和代理调用，核对实际内容与重启后的索引复用。

### 构建 npm 分发包

维护者需要 Go、Python 3.10+ 和 Node.js/npm。在项目根目录运行以下命令。

```sh
python scripts/package-npm.py
python scripts/check-npm.py bin/nl4ever-lazy-mcp-0.1.0.tgz
npm publish --dry-run ./bin/nl4ever-lazy-mcp-0.1.0.tgz --access public
```

构建脚本从 `config.go` 读取版本，交叉编译六个程序，将启动器、清单、README 和第三方许可一起打入 TGZ。检查脚本核对文件清单、平台和执行权限，在隔离目录离线安装并验证配置、索引与演示调用。发布时使用已验证的 TGZ 路径。
