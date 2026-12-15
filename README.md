# lazy-mcp

**lazy-mcp 是一个 MCP 网关，按需启动本地程序、连接远程服务。** 客户端通过一个入口接入多个服务。助手用 `lazy_find` 查找工具和查看参数，用 `lazy_call` 执行调用。

[English quick start](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/README.en.md) · [接入自己的服务](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/guide.md) · [配置参考](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/configuration.md) · [常见问题](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/troubleshooting.md)

## 为什么使用 lazy-mcp

- **减少启动等待。** 部分 MCP 服务在初始化时需要加载本地依赖、验证凭据或连接远程系统。客户端启动时只需连接网关。即使某个服务暂时不可用，也能先使用其他服务，无需等待它连接超时。
- **减少工具定义占用的上下文。** 对于会将工具说明和参数定义预先加入模型提示词的客户端，网关只提供两个固定工具。搜索命中多个工具时先返回摘要，定位到单个工具时再提供[完整定义](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/guide.md#如何减少工具说明占用的上下文)。
- **释放空闲资源。** 网关在同一会话内复用连接，默认空闲 5 分钟后关闭。可按服务调整[空闲超时](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/configuration.md#超时和缓存)。
- **管理工具的可用范围。** 用 `notes/search` 和 `tickets/search` 区分同名工具，还可以为每个服务设置[允许和拒绝列表](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/configuration.md#限制可用工具)，只开放需要的工具。

例如，笔记服务在本机运行，工单系统需要连接公司内网。即使 VPN 尚未连接，你也可以直接搜索本地笔记。网关只在需要获取工单工具清单或执行工单操作时才会[连接工单服务](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/guide.md#什么时候会连接下游服务)。

客户端需支持 **stdio MCP**。下游可以使用 stdio、Streamable HTTP 或 SSE。网关只代理工具，依赖独立资源、提示词或交互式授权的服务请先看[适用范围](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/configuration.md#运行边界)。

## 选择安装方式

| 你的环境 | 从这里开始 |
| --- | --- |
| Windows、macOS、Linux 的 x64 或 ARM64，已装 Node.js 18+ | [npm 安装](#npm-安装) |
| Windows x64，希望解压即用 | [Windows 便携版](#windows-便携版) |
| 本机测试或开发，已装 Go 1.25+ | [直接从源码运行，无需全局安装](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/development.md#本机直接测试) |

### npm 安装

请认准 [`@nl4ever/lazy-mcp`](https://www.npmjs.com/package/@nl4ever/lazy-mcp)。**包名要带 `@nl4ever/`，安装后的命令叫 `lazy-mcp`。** npm 上的无前缀同名包属于另一个项目。如果电脑上已有这个命令，先[核对安装路径](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/troubleshooting.md#命令找不到或版本不对)。

```sh
npm install -g @nl4ever/lazy-mcp@0.1.0
lazy-mcp --version
```

应输出 `0.1.0`。npm 包已包含上表所列平台的原生程序。版本号取自 Go 源码，与 [GitHub v0.1.0](https://github.com/NikolaNddTesla/lazy-mcp/releases/tag/v0.1.0) 一致。只想查看版本，可运行 `npx -y @nl4ever/lazy-mcp@0.1.0 --version`。

**第一次运行**，在 PowerShell、Bash 或 zsh 中逐行执行以下命令。内置演示在本机运行，无需 API 密钥或额外的 MCP 服务。

```sh
lazy-mcp init
lazy-mcp check
lazy-mcp find --server demo
echo '{"a":17,"b":25}' | lazy-mcp call demo/add -
```

| 执行到哪一步 | 正常情况下会看到什么 |
| --- | --- |
| `init` | 打印新建的 `config.json` 路径。已有文件不会被覆盖，可[单独试用](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/guide.md#单独试用) |
| `check` | 首次显示 `demo [stdio] ok (cold)`。此时还没启动演示服务 |
| `find` | 返回 `demo/add` 和 `demo/echo` 两个工具 |
| `call` | 返回的 `structuredContent` 中包含 `"sum": 42`。末尾的 `-` 表示从管道读取 JSON |

PowerShell 如果提示禁止运行脚本，可把命令名换成 `npm.cmd`、`npx.cmd` 和 `lazy-mcp.cmd`。看到 `42` 后就可以[接入客户端](#接入客户端)。

### Windows 便携版

1. 下载 [Windows x64 ZIP](https://github.com/NikolaNddTesla/lazy-mcp/releases/download/v0.1.0/lazy-mcp-0.1.0-windows-amd64.zip)，可在[发布页](https://github.com/NikolaNddTesla/lazy-mcp/releases/tag/v0.1.0)核对 SHA-256。解压到准备长期使用的目录。
2. 双击 `setup.cmd`。它会在解压目录创建或沿用 `config.json`，检查配置并打印 JSON 和 Codex TOML。无需再执行 `init`。
3. 在解压目录打开 PowerShell 验证加法。看到 `"sum": 42` 后，按下一节合并刚才打印的配置。

```powershell
.\lazy-mcp.exe find --config .\config.json --server demo
'{"a":17,"b":25}' | .\lazy-mcp.exe call --config .\config.json demo/add -
```

便携版本身无需安装 Node.js、Go 或 Python。你添加的下游程序仍需各自的运行环境。

## 接入客户端

先选一种与你的客户端匹配的方式。命令只打印配置，**不会修改客户端已有设置**。便携版可直接使用 `setup.cmd` 的输出。

| 客户端怎么配置 | npm 安装后运行 | 如何填写 |
| --- | --- | --- |
| 使用 `mcpServers` 的 JSON 文件 | `lazy-mcp client` | 把 `lazy-mcp` 条目合并进已有的 `mcpServers`，保留其他条目 |
| 使用表单添加 MCP 服务 | `lazy-mcp client` | 名称填 `lazy-mcp`，类型选 `stdio`，照抄 `command`，将 `args` 中每一项分别填入参数栏 |
| Codex 的 TOML 文件 | `lazy-mcp client --format codex` | 在 `config.toml` 中添加或更新 `[mcp_servers.lazy-mcp]` 这一节 |

保存后重新加载客户端，确认能看到 `lazy_find` 和 `lazy_call`。复制下面这句话就能做一次端到端测试。

> 请用 lazy_find 查看 demo 服务的工具，再用 lazy_call 调用 demo/add，参数 a 为 17，b 为 25。告诉我工具实际返回的结果。

如果工具调用记录中有 `demo/add`，并且结果为 **42**，说明客户端、网关和下游已经连通。

## 换成自己的服务

**客户端配置**决定如何启动 lazy-mcp。**网关配置**决定可用的下游服务，文件路径由 `lazy-mcp init` 打印。把已有服务的 `command` 和 `args`，或远程服务的 `url`，放进网关 `config.json` 的 `mcpServers`。请保留客户端里的网关入口，避免把网关添加为自己的下游。

通过 `lazy_call` 验证迁移成功后，建议在客户端禁用该服务的原直连条目，避免重复启动和重复加载工具定义。

[按步骤接入第一个真实服务](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/guide.md) · [查看配置样例与权限设置](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/configuration.md) · [处理冷启动、路径和连接问题](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/troubleshooting.md)

## 进一步了解

- [开发与打包](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/development.md) · [平台验证记录](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/verification.md) · [本机性能对比](https://github.com/NikolaNddTesla/lazy-mcp/blob/main/docs/comparison.md)
- [报告问题](https://github.com/NikolaNddTesla/lazy-mcp/issues)时请附上操作系统、版本、复现步骤和已脱敏的错误信息。
