# 0.1.0 独立实现的验证记录

测试日期为 2026-12-15（上海）。Windows x64，Go 1.27.2，官方 MCP Go SDK v1.9.1。运行包和本机配置均不进入 Git。

## 已执行

- `go mod verify`、`go vet ./...`、`go test -race -count=2 ./...` 通过。22 个顶层测试，`go test -coverprofile bin/coverage.out ./...` 的语句覆盖率为 75.0%。
- `go test -run '^$' -bench . -benchmem ./...` 使用 20 个虚拟服务、每个 100 个工具的本地索引，查询 `tool_037`。一次运行测得 79,135 ns/op，12,648 B/op，117 allocs/op。此测试不启动远程服务，不计模型或协议传输耗时。
- Windows 启动真实子进程验证分页、并发、回收、取消、断线不重放、动态更新和配置热重载。使用环回 HTTP、SSE 端点验证固定请求头和禁止重定向。
- 使用 Node 22.23.3、MCP TypeScript SDK 1.32.2 和 Ego Lite MCP 2.3.0 的只读 `ego_help` 联调。客户端直接连接时有 18 个工具，工具数组的紧凑 JSON 为 35,700 UTF-8 字节。通过网关时有 2 个工具，890 字节。工具定义、返回文本和结构化结果已核对。第二次启动搜索已索引工具时，下游启动次数为 0。工具列表长度不等同于完整会话 token 消耗。
- `python scripts/check-package.py bin/lazy-mcp-0.1.0-windows-amd64.zip` 通过。校验 SHA-256、ZIP 文件清单、含中文与空格的解压路径、重复安装、配置输出与示例加法。
- Linux amd64 和 Darwin arm64 通过交叉编译，未在这两个系统上实际运行。

## 后续对比方法

先冻结独立实现，再使用同一台机器和相同的隔离下游服务测量各实现。区分用户正在使用的可执行文件和开发项目的构建模式。使用临时配置、虚构数据和全新索引，不操作现有客户端。记录握手后可见工具数和紧凑 JSON 字节数、首次发现启动数、调用结果、搜索是否可复用跨进程索引、空闲回收行为以及已预热调用的延迟。全局搜索、选服务和已知工具直接执行分开看。计时只反映这台机器上的样本，不作通用性能承诺。

## npm 分发验收

2026-12-16（上海），用 Go 1.26.2 构建 `@nl4ever/lazy-mcp@0.1.0`。网关的 Go 源码沿用原 v0.1.0 标签。npm 的 `lazy-mcp` 命令使用 Node.js 启动对应平台的程序，`client` 生成的配置直接使用该程序的绝对路径。

- `go mod verify`、`go vet ./...`、`go test -count=1 ./...` 通过。
- Windows x64 和 Ubuntu x64（WSL）均使用空缓存、临时安装目录和独立配置做离线安装。验证了重复初始化保护、JSON 和 Codex TOML 输出、索引复用、标准输入传参、MCP 握手、`lazy_find` 和 `lazy_call`。调用 `demo/add` 得到 42。
- 另用 TypeScript MCP SDK 连接 Windows 下的 npm 启动器和 `client` 生成的原生入口。首次查询为冷启动状态，第二次连接能复用索引，两次均只暴露两个工具。
- Windows ARM64、Linux ARM64、macOS x64 和 macOS ARM64 做了交叉编译、可执行文件格式和架构检查，未在对应系统实机运行。
- 发布包仅含清单、README、启动器、第三方许可和六个原生可执行文件。可用 `python scripts/check-npm.py bin/nl4ever-lazy-mcp-0.1.0.tgz` 复验本机安装和 MCP 通信。

## 公开下载与文档复验

2026-12-16（上海）复验了 [npm v0.1.0](https://www.npmjs.com/package/@nl4ever/lazy-mcp/v/0.1.0) 和 [GitHub v0.1.0](https://github.com/NikolaNddTesla/lazy-mcp/releases/tag/v0.1.0)。两种分发方式的 Go 源码版本相同，包含的文件和压缩格式有所不同。

- npm 的 `latest` 指向 `0.1.0`。匿名下载 TGZ 后与本地验收包逐字节一致，大小为 20,255,629 字节，SHA-512 与 npm 的 `dist.integrity` 一致。在 Windows x64 使用空缓存从公开源安装，分别通过启动器和生成的原生入口连接 TypeScript MCP SDK，演示加法均返回 42。
- 从 GitHub 下载原 Windows x64 ZIP 和校验文件，SHA-256 为 `b8048e1d77ed3a51294b8572a27bc9bce0c0dd8b3c339e3cb255a6fd7291434b`。含中文和空格的路径、重复运行 `setup.cmd`、客户端输出和真实 stdio 调用均通过。
- [真实下游示例](guide.md)使用公开的 `ego-browser-mcp@2.3.0`，仅允许 `ego_help`。工具列表只返回这一项，帮助调用成功，查询列表以外的工具得到 `DENIED`。
- [源码测试](development.md#本机直接测试)在 Windows x64 上完成编译和重复启动。使用独立缓存，通过生成的本地客户端配置完成加法和中文回显，下游启动一次。Linux x64 使用交叉编译产物在 Ubuntu（WSL）中运行 Bash 示例，冷启动与索引复用均通过。
- 解析中文和英文指南的 JSON 样例，用 `check` 校验本地、Streamable HTTP 和 SSE 模板。示例域名仅作占位，验证没有访问这些地址。复测了分页、精确查询、索引、允许和拒绝列表、PowerShell 与 cmd.exe 管道传参。
