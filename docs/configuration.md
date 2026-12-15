# 配置参考

[返回首页](../README.md) · [接入教程](guide.md) · [故障排查](troubleshooting.md)

## 找到正在使用的文件

运行 `lazy-mcp client`，查看输出中 `--config` 后面的绝对路径。这个命令仅生成客户端片段，即使文件还没创建也能打印路径。已连接的客户端以它自己保存的 `args` 为准。

网关依次检查命令行 `--config FILE`、环境变量 `LAZY_MCP_CONFIG` 和系统默认路径。指定了路径却找不到文件时，会报告错误。便携版 `setup.cmd` 显式使用解压目录中的 `config.json`。

| 系统 | 默认配置文件 |
| --- | --- |
| Windows | `%APPDATA%\lazy-mcp\config.json` |
| macOS | `~/Library/Application Support/lazy-mcp/config.json` |
| Linux | `$XDG_CONFIG_HOME/lazy-mcp/config.json`，未设置时为 `~/.config/lazy-mcp/config.json` |

配置文件使用 UTF-8 JSON。顶层只有一个 `mcpServers` 对象。每个服务使用一个唯一名称，长度为 1–64 个字符，可含英文字母、数字、下划线、点或连字符，首字符只能是字母、数字或下划线。重复键、仅大小写不同的重复键、未知字段、注释和尾随逗号都会导致解析失败。

## 配置示例

这是一个本地服务和两个远程服务的模板。使用时只保留需要的条目，换成自己的启动命令、地址、工具名与环境变量。两个远程示例默认禁用，准备好后再移除对应的 `"disabled": true` 字段并调整逗号。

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
      "type": "streamable-http",
      "url": "https://example.org/mcp",
      "headers": { "Authorization": "Bearer ${API_TOKEN}" },
      "deny": ["delete"],
      "disabled": true
    },
    "legacy": {
      "type": "sse",
      "url": "https://example.org/sse",
      "disabled": true
    }
  }
}
```

保存后先运行 `lazy-mcp check`。它能检查配置结构、工作目录、可执行文件和缺少的环境变量。它不会启动服务、验证脚本参数或探测远程地址。需要实际验证连接时，再用 `lazy-mcp find --server documents --refresh` 获取工具列表。

## 选择连接方式

每个服务只能指定 `command` 和 `url` 其中一项。

| 连接方式 | 必填项 | 可选项与限制 |
| --- | --- | --- |
| 本地 stdio | `command` | 可省略 `type`，可配 `args`、`cwd`、`env`，不支持 `headers` |
| Streamable HTTP | `url` | `type` 可省略或写 `http`、`streamable-http`。可配 `headers` |
| 旧式 SSE | `url` 和 `"type": "sse"` | 可配 `headers`。仅凭路径中的 `/sse` 不会切换协议 |

### 本地程序

- `command` 填单个可执行文件名或路径。每个参数单独放入字符串数组 `args`。路径含空格时仍是一个参数，JSON 中的反斜杠写成 `\\`。
- `cwd` 省略时使用配置文件所在目录。相对 `cwd` 从该目录解析，带路径分隔符的相对 `command` 从 `cwd` 解析。只有程序名时通过 PATH 查找。
- 网关直接启动程序，不会隐式执行 shell。Windows 推荐 `.exe` 或解释器配合脚本路径，例如 `"command": "node"` 和 `"args": ["C:\\MCP\\server.js"]`。支持标准 Node.js 安装目录中的 `npm.cmd` 和 `npx.cmd`，其他批处理请改用实际程序入口。
- 子进程默认只继承 PATH、用户目录、临时目录等基础环境。需要传入的凭据和其他变量请在 `env` 中逐项声明。

### 远程地址和密钥

`url` 使用完整的 HTTP 或 HTTPS 地址，不包含用户名、密码或 `#` 片段。传输凭据时使用 HTTPS。远程服务不接受 `args`、`cwd` 或 `env`。网关不自动跟随重定向，会拒绝跨来源请求。`Host`、`Content-Type`、`Mcp-Session-Id` 等协议所需的头由传输层管理。

只有 `env` 和 `headers` 的值支持 `${NAME}` 替换。例如 `"Authorization": "Bearer ${API_TOKEN}"` 读取的是**启动网关的进程**所能看到的 `API_TOKEN`。修改系统环境后，重新启动客户端和网关。缺失的变量会让相应服务不可用，`check` 报告变量名，其他服务仍可使用。

只加载你信任的配置。不要将密钥写入 URL、命令参数、描述、标签或提交到代码库的文件中。下游返回的内容和工具说明同样来自外部。

## 限制可用工具

| 配置 | 效果 |
| --- | --- |
| 省略 `allow` 和 `deny` | 开放该服务的所有工具 |
| `"allow": ["search", "read"]` | 只允许原名为 `search` 和 `read` 的工具 |
| `"allow": []` | 禁止所有工具 |
| `"deny": ["delete"]` | 排除 `delete`。与 `allow` 冲突时，`deny` 优先 |
| `"disabled": true` 或 `"enabled": false` | 整个服务不参与发现和调用 |

列表按下游原名精确匹配，不加 `服务名/` 前缀，不使用通配符。在发现和执行时都会检查权限。客户端对 `lazy_call` 的一次授权可能覆盖多个服务，涉及写入、删除或外发数据时，建议设置明确的 `allow` 并保留人工确认。

## 超时和缓存

各项均按服务配置。时长使用带单位的字符串，如 `"500ms"`、`"30s"`、`"2m"` 或 `"1h30m"`。

| 字段 | 默认值 | 作用 |
| --- | --- | --- |
| `startupTimeout` | `15s` | 连接和分页读取工具清单，必须大于零 |
| `callTimeout` | `2m` | 同一服务的排队等待和实际执行分别使用这个上限，必须大于零 |
| `idleTimeout` | `5m` | 空闲后关闭连接。`0s` 关闭空闲回收，适合依赖内存会话的服务 |
| `cacheTTL` | `24h` | 工具索引有效期。`0s` 只在连接期间保留内存索引 |

- `description` 和 `tags` 让助手在没有索引时也能找到服务。工具索引保存描述、参数结构等定义，可能包含下游提供的示例或默认值。敏感服务可用 `"cacheTTL": "0s"`。
- 缓存默认在系统用户缓存目录下的 `lazy-mcp/v1`，用 `LAZY_MCP_CACHE` 可指定其他目录。配置或权限变更可能切换索引文件，旧文件不会自动删除。关闭磁盘缓存也不会删除历史文件。
- 网关下次处理请求时读取配置变化，保留未变连接。被修改或移除的服务会在在途请求结束后关闭。配置暂时无效时拒绝新请求，修复后自动恢复。
- 尚未建立连接的服务可复用其他进程生成的磁盘索引，每个服务至多每秒检查一次。下游发送 `notifications/tools/list_changed` 后，旧索引失效，再次选择服务可取到最新定义。

## 运行边界

- 网关基于 [MCP Go SDK v1.9.1](https://github.com/modelcontextprotocol/go-sdk/tree/v1.9.1) 构建。上游使用 stdio，下游以 `2025-11-25` 发起协议协商。支持工具调用，暂不代理独立的 prompts、resources、sampling 或交互式授权流程。
- 首次调用会连接实际服务并核对工具清单。同一服务串行执行，不同服务互相独立，最多同时建立 4 个连接或刷新清单。每个客户端会话维护独立连接，跨进程可复用索引，不能靠索引共享浏览器等内存会话。
- 工具结果可包含文本、图片、音频、资源链接、结构化结果、进度和工具错误。超时或断线后不会自动重放业务调用。写操作结果不确定时，先在目标系统核实。
- 配置文件上限 4 MiB，单个索引文件上限 32 MiB，单个服务最多读取 10,000 个工具。stdio 的单条消息受 SDK 默认 16 MiB 限制。
