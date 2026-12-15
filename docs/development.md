# 从源码测试与打包

[返回首页](../README.md) · [配置参考](configuration.md) · [验证记录](verification.md) · [本机对比](comparison.md)

## 本机直接测试

如果这台机器用来开发或验证改动，直接编译当前检出版本即可。需要 Go 1.25+，首次构建可能要下载 Go 模块。内置演示无需 npm 全局安装，也不要求先下载 Release。

以下命令从仓库根目录执行。测试程序、演示配置和索引放在 Git 已忽略的 `bin/dev` 中。第一次运行时请使用新的测试目录，避免连接已有配置里的服务。

### Windows PowerShell

```powershell
go build -o .\bin\dev\lazy-mcp.exe .
```

确认构建成功后，在同一个窗口运行以下命令。`& { ... }` 结束时会恢复原来的缓存环境变量和工作目录。

```powershell
& {
    $oldCache = $env:LAZY_MCP_CACHE
    Push-Location .\bin\dev
    try {
        $env:LAZY_MCP_CACHE = Join-Path $PWD 'cache'
        if (-not (Test-Path -LiteralPath .\config.json)) {
            .\lazy-mcp.exe init --config .\config.json
        }
        .\lazy-mcp.exe check --config .\config.json
        .\lazy-mcp.exe find --config .\config.json --server demo
        '{"a":17,"b":25}' | .\lazy-mcp.exe call --config .\config.json demo/add -
    } finally {
        $env:LAZY_MCP_CACHE = $oldCache
        Pop-Location
    }
}
```

### macOS 和 Linux

```sh
go build -o ./bin/dev/lazy-mcp .
```

确认构建成功后执行下面的代码。括号内的环境变量只对这个子 shell 生效。

```sh
(
  set -e
  cd ./bin/dev
  export LAZY_MCP_CACHE="$PWD/cache"
  if [ ! -f ./config.json ]; then
    ./lazy-mcp init --config ./config.json
  fi
  ./lazy-mcp check --config ./config.json
  ./lazy-mcp find --config ./config.json --server demo
  echo '{"a":17,"b":25}' | ./lazy-mcp call --config ./config.json demo/add -
)
```

### 如何确认跑的是本地代码

- 使用上面带路径的命令。新配置会列出 `demo/add` 和 `demo/echo`，加法的 `structuredContent.sum` 应为 `42`。演示配置中的 `command` 应指向 `bin/dev` 里的程序。
- 想连客户端时，在 `bin/dev` 里执行 `.\lazy-mcp.exe client --config .\config.json --format codex`，macOS 或 Linux 改用 `./lazy-mcp`。JSON 客户端去掉 `--format codex`。生成器只会打印片段。
- 测试与正式入口共存时，把**客户端里的条目名**改成 `lazy-mcp-dev`，保留生成的 `command` 和 `args`。需要完全隔离索引时，在测试入口的环境变量里把 `LAZY_MCP_CACHE` 设成 `bin/dev/cache` 的绝对路径。终端内临时设置的变量不会自动写入客户端配置。
- 修改源码后，在仓库根目录再次构建到同一路径即可。Windows 如提示文件占用，先停止使用测试入口的客户端进程。`init` 会记录程序的绝对路径，因此不要用 `go run . init` 生成长期配置。

## 回归测试

```sh
go mod verify
go vet ./...
go test -count=1 ./...
go test -race ./...
go test -run '^$' -bench . -benchmem ./...
```

竞态测试需要支持 cgo 的编译器。测试自带临时 stdio 服务和本机 HTTP、SSE 端点。更多复现条件见[验证记录](verification.md)。

可选的 `scripts/interop.mjs` 需要 Node.js 和已安装 TypeScript MCP SDK 的下游项目。先编译 `go build -o bin/lazy-mcp.exe .`，macOS 和 Linux 去掉 `.exe`。脚本使用 `bin` 下的程序，接受下游的 Node 入口路径和一个无需参数的工具名。它会直连和通过网关分别调用该工具，核对结果和索引复用。务必选择无副作用的工具。

## Windows 便携包

在 Windows x64 上使用 PowerShell 和本机 Go 工具链。以下验收命令还需要 Python。

```powershell
.\scripts\package.ps1
python scripts/check-package.py bin/lazy-mcp-0.1.0-windows-amd64.zip
```

打包脚本会生成 ZIP 和对应的 `.sha256` 文件。检查脚本验证校验值、文件清单、含中文和空格的解压路径、重复运行 `setup.cmd`、客户端配置与真实 stdio 调用。

## npm 分发包

维护者需要 Go、Python 3.10+ 和 Node.js/npm。下面以 v0.1.0 为例，版本变化时同步调整验收命令中的文件名。

```sh
python scripts/package-npm.py
python scripts/check-npm.py bin/nl4ever-lazy-mcp-0.1.0.tgz
npm publish --dry-run ./bin/nl4ever-lazy-mcp-0.1.0.tgz --access public
```

构建脚本从 `config.go` 提取版本，交叉编译 Windows、Linux、macOS 的 x64 和 ARM64 程序，并把启动器、清单、当前 README 和第三方许可打入 TGZ。验收脚本核对平台与执行权限，在隔离目录离线安装并验证配置、索引、MCP 握手与演示调用。`--dry-run` 用于预览。正式发布时使用完成验收的同一份 TGZ。

npm 的版本号对应网关源码版本。已发布的 TGZ 和 ZIP 内含打包时的说明，最新使用文档随 [main 分支](https://github.com/NikolaNddTesla/lazy-mcp#readme) 更新。重建同一源码版本时，文档、工具链或打包内容的变化都可能改变压缩包哈希。
