"""Smoke-test a Windows portable archive in a temporary, isolated directory."""
from pathlib import Path
from tempfile import TemporaryDirectory
import hashlib
import json
import os
import subprocess
import sys
import zipfile

root = Path(__file__).resolve().parents[1]
archive = Path(sys.argv[1]).resolve()
checksum = archive.with_name(archive.name + ".sha256").read_text().split()[0]
assert hashlib.sha256(archive.read_bytes()).hexdigest() == checksum
with TemporaryDirectory(prefix="安装 smoke ", dir=root / "bin") as temp:
    folder = Path(temp).resolve()
    assert folder.parent == (root / "bin").resolve()
    with zipfile.ZipFile(archive) as z:
        assert sorted(z.namelist()) == ["README.md", "THIRD-PARTY-NOTICES.txt", "lazy-mcp.exe", "setup.cmd"]
        z.extractall(folder)

    exe = folder / "lazy-mcp.exe"
    cfg = folder / "config.json"
    env = dict(os.environ, LAZY_MCP_CONFIG=str(cfg), LAZY_MCP_CACHE=str(folder / "cache"))

    def run(*args, data=None, valid=True):
        result = subprocess.run(args, input=data, cwd=folder, capture_output=True,
                                env=env, timeout=15, creationflags=subprocess.CREATE_NO_WINDOW)
        if (result.returncode == 0) != valid:
            raise RuntimeError((args, result.returncode, result.stderr, result.stdout))
        return result.stdout

    def setup():
        return run(os.environ["COMSPEC"], "/d", "/c", "setup.cmd", "--no-pause")

    assert b"mcpServers" in setup()
    original = cfg.read_bytes()
    assert b"mcpServers" in setup()
    run(exe, "init", valid=False)
    assert cfg.read_bytes() == original
    host = json.loads(run(exe, "client"))["mcpServers"]["lazy-mcp"]
    assert Path(host["command"]) == exe and Path(host["args"][-1]) == cfg
    assert b"[mcp_servers.lazy-mcp]" in run(exe, "client", "--format", "codex")
    assert b"cold" in run(exe, "check")
    assert not (folder / "cache").exists()
    assert json.loads(run(exe, "find", "--server", "demo"))["total"] == 2
    assert json.loads(run(exe, "find", "回显"))["definition"]["name"] == "echo"
    assert b"indexed" in run(exe, "check")
    result = json.loads(run(exe, "call", "demo/add", "-", data=b'{"a":17,"b":25}'))
    assert result["structuredContent"] == {"sum": 42}
    print("PASS: checksum, archive allowlist, Unicode paths, repeated setup, client snippets, cold/primed search, real stdio call")
