"""Inspect and offline-install the exact npm archive, never the user's global prefix."""
import asyncio
import json
import os
from pathlib import Path
import shutil
import struct
import subprocess
import sys
import tarfile
from tempfile import TemporaryDirectory

archive = Path(sys.argv[1]).resolve()
win = os.name == "nt"
npm = shutil.which("npm.cmd" if win else "npm")
assert npm and shutil.which("node"), "Node.js and npm required"


def check_header(header, system, cpu):
    arm = cpu == "arm64"
    if system == "win32":
        assert header[:2] == b"MZ"
        offset = struct.unpack_from("<I", header, 60)[0]
        assert header[offset:offset+4] == b"PE\0\0"
        assert struct.unpack_from("<H", header, offset+4)[0] == (0xAA64 if arm else 0x8664)
    elif system == "linux":
        assert header[:6] == b"\x7fELF\x02\x01"
        assert struct.unpack_from("<H", header, 18)[0] == (183 if arm else 62)
    else:
        assert struct.unpack_from("<II", header) == (0xFEEDFACF, 0x100000C if arm else 0x1000007)


async def check_stdio(launcher, work, env, version):
    # Drive a real MCP session through Node, including a clean stdin EOF.
    proc = await asyncio.create_subprocess_exec(
        "node", launcher, cwd=work, env=env, stdin=asyncio.subprocess.PIPE, stdout=asyncio.subprocess.PIPE)

    async def send(method, params, request_id=None):
        payload = {"jsonrpc": "2.0", "method": method, "params": params}
        if request_id is not None:
            payload["id"] = request_id
        proc.stdin.write(json.dumps(payload).encode() + b"\n")
        await proc.stdin.drain()
        if request_id is not None:
            while True:
                reply = json.loads(await asyncio.wait_for(proc.stdout.readline(), 10))
                if "id" in reply:
                    assert reply["id"] == request_id and "error" not in reply, reply
                    return reply["result"]

    try:
        hello = await send("initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                           "clientInfo": {"name": "npm-check", "version": "1"}}, 1)
        assert hello["serverInfo"]["name"] == "lazy-mcp"
        assert hello["serverInfo"]["version"] == version
        await send("notifications/initialized", {})
        listing = await send("tools/list", {}, 2)
        assert sorted(tool["name"] for tool in listing["tools"]) == ["lazy_call", "lazy_find"]
        found = await send("tools/call", {"name": "lazy_find", "arguments": {"server": "demo"}}, 3)
        assert found["structuredContent"]["total"] == 2
        args = {"id": "demo/add", "arguments": {"a": 17, "b": 25}}
        called = await send("tools/call", {"name": "lazy_call", "arguments": args}, 4)
        assert called["structuredContent"] == {"sum": 42}
    finally:
        proc.stdin.close()
        try:
            await asyncio.wait_for(proc.wait(), 10)
        except asyncio.TimeoutError:
            proc.kill()
            await proc.wait()
            raise
    assert proc.returncode == 0


with tarfile.open(archive) as tar:
    expected = {"package/" + n for n in ("package.json", "README.md", "cli.cjs", "THIRD-PARTY-NOTICES.txt")}
    manifest = json.load(tar.extractfile("package/package.json"))
    assert manifest["name"] == "@nl4ever/lazy-mcp" and manifest["bin"] == {"lazy-mcp": "cli.cjs"}
    assert not manifest.get("scripts") and not manifest.get("dependencies")
    assert set(manifest["os"]) == {"win32", "linux", "darwin"}
    assert set(manifest["cpu"]) == {"x64", "arm64"}
    assert tar.getmember("package/cli.cjs").mode == 0o755
    assert (manifest["name"] + "@" + manifest["version"]).encode() in tar.extractfile("package/README.md").read()
    for system in manifest["os"]:
        for cpu in manifest["cpu"]:
            target = f"package/native/lazy-mcp-{system}-{cpu}" + (".exe" if system == "win32" else "")
            expected.add(target)
            assert tar.getmember(target).mode == 0o755
            check_header(tar.extractfile(target).read(4096), system, cpu)
    assert sorted(tar.getnames()) == sorted(expected) and all(m.isfile() for m in tar)

with TemporaryDirectory(prefix="lazy npm 验收 ") as temp:
    work = Path(temp).resolve()
    prefix = work / "prefix"
    cfg = work / "config.json"
    env = dict(os.environ, LAZY_MCP_CONFIG=str(cfg), LAZY_MCP_CACHE=str(work / "cache"))

    def run(*args, data=None, valid=True):
        result = subprocess.run(args, cwd=work, env=env, input=data, capture_output=True, timeout=45)
        if (result.returncode == 0) != valid:
            raise RuntimeError((args, result.returncode, result.stderr, result.stdout))
        return result.stdout

    run(npm, "install", "--global", "--prefix", prefix, "--cache", work / "empty-cache",
        "--offline", "--ignore-scripts", "--no-audit", "--no-fund", archive)
    command = prefix / ("lazy-mcp.cmd" if win else "bin/lazy-mcp")
    assert run(command, "--version").decode().strip() == manifest["version"]
    run(command, "init")
    original = cfg.read_bytes()
    run(command, "init", valid=False)
    assert cfg.read_bytes() == original
    assert b"cold" in run(command, "check")
    assert not (work / "cache").exists()
    assert json.loads(run(command, "find", "--server", "demo"))["total"] == 2
    assert b"indexed" in run(command, "check")
    assert json.loads(run(command, "find", "回显"))["definition"]["name"] == "echo"
    args = b'{"a":17,"b":25}'
    assert json.loads(run(command, "call", "demo/add", "-", data=args))["structuredContent"] == {"sum": 42}
    assert b"[mcp_servers.lazy-mcp]" in run(command, "client", "--format", "codex")
    host = json.loads(run(command, "client"))["mcpServers"]["lazy-mcp"]
    exe = Path(host["command"])
    assert exe.is_file() and exe.is_relative_to(prefix) and exe.parent.name == "native"
    assert host["args"] == ["serve", "--config", str(cfg)]
    assert run(exe, "version").decode().strip() == manifest["version"]
    asyncio.run(check_stdio(exe.parent.parent / "cli.cjs", work, env, manifest["version"]))
    print("PASS", sys.platform, manifest["name"], manifest["version"],
          "six binaries, offline install, init, client, cold/indexed search, stdio handshake, lazy_find, lazy_call = 42")
