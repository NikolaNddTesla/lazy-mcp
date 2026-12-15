# 从演示到自己的 MCP 服务

[返回首页](../README.md) · [配置参考](configuration.md) · [故障排查](troubleshooting.md)

已经跑通 `demo/add`？直接从[迁移一个已有服务](#迁移一个已有服务)开始。以下命令以 npm 全局安装为例，Windows 便携版的命令见[本页末尾](#便携版命令)。

## 单独试用

已有 `config.json`，或者只想在当前目录体验时，可以给演示单独指定文件。请选择一个可写目录。如果同名文件已存在，换一个文件名并同步替换下面所有路径。

```sh
lazy-mcp init --config ./demo-only.json
lazy-mcp check --config ./demo-only.json
lazy-mcp find --config ./demo-only.json --server demo
echo '{"a":17,"b":25}' | lazy-mcp call --config ./demo-only.json demo/add -
lazy-mcp client --config ./demo-only.json
```

看到 `"sum": 42` 就可以了。想让客户端也用这份文件，合并最后一行的输出。Codex 用户改用 `lazy-mcp client --config ./demo-only.json --format codex`。试用完成后，先移除客户端里指向此文件的测试条目，再按需要清理演示文件。

> `--config` 放在子命令后，查询词、工具 ID 等位置参数前。它只对本次命令生效。下文默认使用 `lazy-mcp init` 创建的用户配置，继续使用单独文件时请带上同一个 `--config`。

## 迁移一个已有服务

假设客户端里有一个能正常使用的 `notes` 服务。目标是保留原有功能，让它只在需要时启动。

1. **先保留原来的连接。** 备份客户端设置。运行 `lazy-mcp client`，输出中 `--config` 后面的路径就是网关要读取的文件。如果文件还没创建，先运行 `lazy-mcp init`。
2. **复制一个服务。** 打开这个文件，在 `mcpServers` 内与 `demo` 平级添加 `notes`。本地程序复制 `command`、`args` 及必要的 `env`、`cwd`，远程服务复制 `url` 和所需的 `headers`。客户端专用的其他字段请对照[配置参考](configuration.md)再填。
3. **检查并发现工具。** 用下面三行命令确认路径有效、服务已列出、工具能被发现。第三行可能启动该程序或连接远程服务，请先确认来源可信。
4. **在客户端验证。** 让助手用 `lazy_find` 查看 `notes`，选择一个只读工具，再通过 `lazy_call` 验证。确认调用记录使用了网关后，可以禁用客户端中的原直连条目，避免重复启动。

```sh
lazy-mcp check
lazy-mcp find
lazy-mcp find --server notes
```

下面是只包含 `notes` 的完整配置示意。将 `node` 和脚本路径换成你已有 MCP 服务的实际启动方式。保留演示时，只复制 `notes` 这一项，记得在两项之间加逗号。

```json
{
  "mcpServers": {
    "notes": {
      "command": "node",
      "args": ["./dist/server.js"],
      "cwd": "./notes",
      "description": "在团队笔记中查找项目文档",
      "tags": ["笔记", "文档", "notes"]
    }
  }
}
```

这里 `./notes` 是相对于 `config.json` 所在目录的路径，示例脚本应该位于 `notes/dist/server.js`。从其他客户端迁移时，使用绝对路径最省事。若工具涉及写入或敏感数据，先按[允许列表](configuration.md#限制可用工具)限制权限。

## 实例 · 只开放浏览器帮助

这个可选示例适合已经配置好 [Ego Lite 和 ego-browser-mcp](https://github.com/NikolaNddTesla/ego-browser-mcp) 的用户。它只读取本地帮助，无需打开网页。该下游的 v2.3.0 要求 Node.js 22+，网关自身的 npm 启动器要求 Node.js 18+。

1. 运行 `ego-browser-mcp --config`，保留它生成的 `command`、`args` 和 `env`。这三项含有本机实际路径。
2. 把 `mcpServers` 内的 `ego-browser-mcp` 条目复制到网关配置文件的 `mcpServers` 中。在这个服务内，与 `env` 平级添加 `"allow": ["ego_help"]`，保存。
3. 执行下面的命令。查询结果应只有 `ego-browser-mcp/ego_help`，最后一行会返回帮助文本。

```sh
lazy-mcp check
lazy-mcp find --server ego-browser-mcp
lazy-mcp call ego-browser-mcp/ego_help
```

`allow` 使用下游提供的原名 `ego_help`。调用时再加上服务名，使用完整 ID `ego-browser-mcp/ego_help`。如果你需要更多工具，逐个把原名加入 `allow`。

## 告诉助手怎样使用

可以把下面这段话发给助手，或放进客户端的工具使用说明。

> 先用 lazy_find 查看可用服务。按任务选择一个服务，再用它的名称查询工具。调用前按完整 ID 查看参数定义，使用 lazy_call 传入 id 和 arguments。若操作会写入、删除或发送数据，先向我确认。超时后先核对实际结果。

## 什么时候会连接下游服务

客户端启动网关时，lazy-mcp 会读取并校验配置，向客户端提供 `lazy_find` 和 `lazy_call` 两个工具。此时不会启动下游程序或连接远程服务。下表以 `demo` 为例列出各项操作的连接时机。

| 操作 | 工具 | JSON 参数 | 连接行为 |
| --- | --- | --- | --- |
| 列出服务 | `lazy_find` | `{}` | 只读取本地信息 |
| 按关键词搜索 | `lazy_find` | `{"query":"回显"}` | 只搜索服务信息和有效索引 |
| 查看服务的工具 | `lazy_find` | `{"server":"demo"}` | 优先读取有效索引，未命中时只连接 `demo` |
| 查看完整参数 | `lazy_find` | `{"query":"demo/add"}` | 优先读取有效索引，未命中时只连接 `demo` |
| 强制刷新清单 | `lazy_find` | `{"server":"demo","refresh":true}` | 通过已有或新建的连接向 `demo` 请求最新清单 |
| 执行加法 | `lazy_call` | `{"id":"demo/add","arguments":{"a":17,"b":25}}` | 复用或建立到 `demo` 的连接，实际执行工具 |

**首次查询或调用可能需要等待。** 例如，内网工单系统离线时，助手仍能搜索本地笔记，也能从有效索引中查看工单工具的参数。提交工单时需要恢复内网连接，并完成工单服务的初始化。

同一网关进程会复用已建立的连接。默认空闲 5 分钟后关闭连接，`init` 创建的 `demo` 单独设置为 30 秒。需要保留内存会话的服务可以单独调整 [`idleTimeout`](configuration.md#超时和缓存)。

## 如何减少工具说明占用的上下文

网关初始只提供 `lazy_find` 和 `lazy_call` 的定义。后续可以根据已知信息缩小查询范围。

- **只知道任务内容时，先按关键词搜索。** 命中多个工具时，`lazy_find` 返回工具 ID 和摘要。每项摘要包含最多 150 个字符的说明和最多 10 个必填参数名。
- **知道服务名时，限定搜索范围。** 例如，`{"server":"demo","query":"add"}` 只在 `demo` 中搜索。服务名可从服务列表的 `service.server` 字段获取。
- **知道工具 ID 时，直接查看参数。** 将 `id` 字段中的完整名称传给 `query`，例如 `{"query":"demo/add"}`。只匹配到一个工具时，返回结果中的 `definition.inputSchema` 会列出完整参数结构。

实际占用的上下文取决于客户端如何处理工具定义和查询结果。`lazy_call` 会转发下游返回的内容，长文档或大量记录仍可能占用较多上下文。如果工具支持分页或限制返回条数，建议只请求当前任务需要的内容。

## 搜索与索引

`lazy-mcp find` 不加参数只列服务。关键词查询只搜索服务名、描述、标签和已有索引。第一次看到 `unindexed`，说明仍有服务没有有效索引，可以主动选择其中一个。指定 `--server` 或完整 ID 时，缓存未命中才需要连接。

```sh
lazy-mcp find
lazy-mcp find --server demo
lazy-mcp find 回显
lazy-mcp find demo/add
lazy-mcp find --server demo --refresh
```

`query` 最多 256 个字符，可与 `server` 同时使用。默认每页 10 项，`limit` 可设为 1–30。收到 `nextOffset` 时将其值作为下一次的 `offset`。例如，演示有两个工具，可以每页看一个。

```sh
lazy-mcp find --server demo --limit 1
lazy-mcp find --server demo --limit 1 --offset 1
```

希望下次按关键词就能查到工具时，执行 `lazy-mcp index demo`。若确实希望连接**所有启用的服务**，用 `lazy-mcp index --all`。这两条命令会请求工具列表，不调用业务工具。关闭磁盘索引的服务无法用 `index` 预建缓存。

## 便携版命令

在解压目录打开 PowerShell。`setup.cmd` 已经创建过配置时，跳过第一行。最后两行按客户端选择一条即可。

```powershell
.\lazy-mcp.exe init --config .\config.json
.\lazy-mcp.exe check --config .\config.json
.\lazy-mcp.exe find --config .\config.json --server demo
'{"a":17,"b":25}' | .\lazy-mcp.exe call --config .\config.json demo/add -
.\lazy-mcp.exe client --config .\config.json
.\lazy-mcp.exe client --config .\config.json --format codex
```

移动解压目录后，需调整 `config.json` 内 `demo.command` 的路径并重新生成客户端配置。参见[安装位置有变化](troubleshooting.md#安装位置有变化)。
