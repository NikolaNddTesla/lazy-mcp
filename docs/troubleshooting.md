# 常见问题和故障排查

[返回首页](../README.md) · [接入教程](guide.md) · [配置参考](configuration.md) · [本机源码测试](development.md#本机直接测试)

先用下面四行定位问题。便携版请使用[解压目录里的命令](guide.md#便携版命令)，自定义配置记得加同一个 `--config`。

```sh
lazy-mcp --version
lazy-mcp client
lazy-mcp check
lazy-mcp find
```

第一行确认程序版本，第二行确认配置路径，第三行检查配置，第四行列出启用的服务。这四步都不会启动下游。若只想看命令帮助，使用 `lazy-mcp help`。

## 命令找不到或版本不对

**npm 包名是 `@nl4ever/lazy-mcp`。** 省略前缀会找到另一个项目，两个项目的命令都叫 `lazy-mcp`。先查清楚已有安装，避免覆盖其他程序。

| 系统 | 检查命令来自哪里 |
| --- | --- |
| Windows PowerShell | `Get-Command lazy-mcp -All` |
| Bash 或 zsh | `type -a lazy-mcp` |

用 `npm list -g @nl4ever/lazy-mcp --depth=0` 检查全局安装，用 `npm prefix -g` 查看位置。Windows 检查这个目录是否在 PATH，macOS 和 Linux 检查它的 `bin` 子目录。修改 PATH 后重开终端和客户端。PowerShell 提示禁止运行脚本时，可直接使用 `npm.cmd`、`npx.cmd` 和 `lazy-mcp.cmd`。

只想临时看版本时使用 `npx -y @nl4ever/lazy-mcp@0.1.0 --version`。`init` 和 `client` 都会记录程序的绝对路径，长期运行时请选择全局安装、固定位置的便携版或[本机源码版](development.md#本机直接测试)，避免依赖会被清理的 npx 缓存。

## 输入 lazy-mcp 后一直没输出

不带子命令等同于 `lazy-mcp serve`，它会等待客户端通过标准输入发送 MCP 消息。手动测试时按 Ctrl+C 退出，运行 `lazy-mcp check` 或 `lazy-mcp find`。客户端连接时由客户端自行启动网关，无需另开常驻终端。

## 接入后，为什么客户端启动时仍会连接下游服务

先检查客户端是否仍启用了该服务的直连配置。确认通过 `lazy_call` 可以正常调用后，禁用对应的直连条目并重新加载客户端。保留直连条目时，客户端仍可能单独启动服务并加载其工具定义。

如果只配置了网关，请检查启动脚本和助手的工具调用记录。列出服务或按普通关键词搜索不会建立下游连接。指定服务或完整工具 ID 时，索引失效或缺失就会触发连接。`lazy-mcp index --all` 会尝试连接所有已启用且支持磁盘缓存的服务来更新索引。详见[连接时机](guide.md#什么时候会连接下游服务)。

## 配置和演示问题

| 现象 | 先检查什么 |
| --- | --- |
| `config missing` | 运行 `lazy-mcp client` 核对路径。首次使用可执行 `lazy-mcp init`，已有文件时改用正确的 `--config` |
| `init` 报文件已存在 | 它拒绝覆盖旧文件。保留原文件，选择[单独试用](guide.md#单独试用) |
| `invalid config` 或 `CONFIG` | 运行 `lazy-mcp check`。检查多余的逗号、注释、重复键、未知字段和 Windows 路径的反斜杠转义 |
| `demo` 找不到 | 自己的配置中可以没有演示服务。用 `lazy-mcp find` 看真实服务名，或生成独立演示文件 |
| `call` 提示 `BAD_INPUT` | 工具 ID 要写全，参数必须为 JSON 对象。用下方的管道示例避免命令行引号转义问题 |
| `MISSING_ENV` | 用 `check` 找到缺失的变量名。在启动客户端的环境中提供变量，再重启客户端和网关 |

PowerShell、Bash 或 zsh 使用以下写法。

```sh
echo '{"a":17,"b":25}' | lazy-mcp call demo/add -
```

Windows 命令提示符（cmd.exe）使用以下写法。

```bat
echo {"a":17,"b":25}| lazy-mcp call demo/add -
```

## 能列出服务，但搜不到工具

`cold` 表示没有有效索引且还没连接，首次使用很常见。`indexed` 表示已有工具索引。`starting`、`ready` 和 `busy` 分别表示正在连接、连接就绪和正在处理请求。状态属于当前网关进程，单独运行的 CLI 不会显示另一个客户端的实时会话。

先把 `demo` 换成实际服务名。下面第一行连接或复用这个服务并强制更新工具清单，第二行查看目标工具的参数。

```sh
lazy-mcp find --server demo --refresh
lazy-mcp find demo/add
```

| 错误 | 处理方式 |
| --- | --- |
| `UNKNOWN_SERVER` | 用 `lazy-mcp find` 核实名称、大小写和启用状态 |
| `UNKNOWN_TOOL` 或 `CONFIG_CHANGED` | 重新发现该服务的工具，使用返回的完整 `id` |
| `DENIED` | 由配置维护者核对 `allow` 与 `deny`。使用下游原名，`deny` 优先 |
| `CONNECT_FAILED` | 检查程序路径、工作目录、参数或远程端点。确认下游只向标准输出写 MCP 协议消息 |
| `INDEX_FAILED` 或 `START_TIMEOUT` | 检查服务能否启动并返回工具清单，确认连接方式与鉴权正确。确有慢启动时再调高 `startupTimeout` |
| `CACHE_WRITE_FAILED` 或 `no cache available` | 检查 `LAZY_MCP_CACHE` 的写入权限、缺失的环境变量，以及是否设置了 `"cacheTTL": "0s"` |
| `TIMEOUT` 或 `CALL_FAILED` | 操作可能已生效。先核实目标系统的状态，尤其是写入、删除和发送操作，避免重复执行 |

## 命令行能跑，客户端却连不上

1. 重新执行 `lazy-mcp client` 或 `lazy-mcp client --format codex`，核对客户端里的 `command` 和 `args`。带空格的路径也要保留为一个完整参数。
2. 确认客户端选择 stdio。网关条目放在客户端里，下游条目放在网关的 `config.json` 里。避免把 `serve` 作为网关自己的下游。
3. 确认客户端进程能读到同一份配置和所需环境变量。保存后重新加载客户端。只看到 `lazy_find` 与 `lazy_call` 是预期行为，用 `lazy_find` 选择下游即可。

## 安装位置有变化

移动便携目录、切换 Node.js 安装位置或更换源码构建目录后，检查两处绝对路径。先把 `config.json` 中 `demo` 的 `command` 改为新程序路径，保留 `"args": ["demo"]`。再用新程序生成客户端片段并更新旧条目。移动整个配置目录后，还要检查相对 `cwd` 是否指向正确位置。

## 升级与卸载

升级前备份 `config.json`。运行 `npm install -g @nl4ever/lazy-mcp@latest` 后，用 `lazy-mcp --version` 和 `lazy-mcp check` 验证。需要固定版本时用 `@0.1.0` 代替 `@latest`。

卸载前先在客户端移除对应条目并停止该连接。npm 用户执行 `npm uninstall -g @nl4ever/lazy-mcp`。便携版和本机测试版按需保留配置后再清理自己的程序目录。配置文件和索引可能含有本地路径或敏感内容，清理前请核实[文件位置](configuration.md#找到正在使用的文件)。

仍有问题时，可以[提交 Issue](https://github.com/NikolaNddTesla/lazy-mcp/issues)。请写明系统、CPU 架构、安装方式、程序版本、失败步骤和错误信息。贴日志前移除密钥、请求头、个人路径和业务数据。
