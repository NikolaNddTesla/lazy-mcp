"""Build one public npm archive with native Go executables. No install scripts."""
import gzip
import hashlib
import io
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
from tempfile import TemporaryDirectory

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / "bin"
NPM = ROOT / "npm"
PKG = json.loads((NPM / "package.template.json").read_text("utf-8"))
VERSION = re.search(r'(?m)^\s*version\s*=\s*"(\d+\.\d+\.\d+)"\s*$',
                    (ROOT / "config.go").read_text("utf-8")).group(1)
PKG["version"] = VERSION
FILENAME = PKG["name"].lstrip("@").replace("/", "-") + "-" + VERSION + ".tgz"


def go(*args, env=None):
    return subprocess.check_output(["go", *args], cwd=ROOT, env=env, encoding="utf-8").strip()


def add(archive, name, data, mode=0o644):
    entry = tarfile.TarInfo("package/" + name)
    entry.mode = mode  # Also preserve Unix executable bits when packaging on Windows.
    entry.size = len(data)
    archive.addfile(entry, io.BytesIO(data))


def build():
    OUT.mkdir(exist_ok=True)
    print(go("mod", "verify"), flush=True)
    modules = {}
    with TemporaryDirectory(dir=OUT, prefix="npm-build-") as tmp:
        package = Path(tmp) / FILENAME
        with package.open("wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as gz, \
                tarfile.open(fileobj=gz, mode="w", format=tarfile.USTAR_FORMAT) as archive:
            add(archive, "package.json", (json.dumps(PKG, indent=2) + "\n").encode())
            add(archive, "README.md", (ROOT / "README.md").read_bytes())
            add(archive, "cli.cjs", (NPM / "cli.cjs").read_bytes(), 0o755)
            for system in PKG["os"]:
                for cpu in PKG["cpu"]:
                    target = system + "-" + cpu
                    env = dict(os.environ, GOOS={"win32": "windows"}.get(system, system),
                               GOARCH={"x64": "amd64"}.get(cpu, cpu), CGO_ENABLED="0")
                    binary = "lazy-mcp-" + target + (".exe" if system == "win32" else "")
                    exe = Path(tmp) / binary
                    print("Building", binary, flush=True)
                    go("build", "-trimpath", "-buildvcs=false", "-mod=readonly",
                       "-ldflags=-s -w", "-o", str(exe), ".", env=env)
                    add(archive, "native/" + binary, exe.read_bytes(), 0o755)
                    template = "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}} {{.Dir}}{{end}}{{end}}"
                    for row in go("list", "-mod=readonly", "-deps", "-f", template, ".", env=env).splitlines():
                        if row:
                            name, ver, path = row.split(" ", 2)
                            modules[name + " " + ver] = Path(path)
            notices = ["Go runtime", (Path(go("env", "GOROOT")) / "LICENSE").read_text("utf-8")]
            for name, path in sorted(modules.items()):
                notices.extend([name, (path / "LICENSE").read_text("utf-8")])
            add(archive, "THIRD-PARTY-NOTICES.txt", "\n".join(notices).encode())
        digest = hashlib.sha512(package.read_bytes()).hexdigest()
        package.replace(OUT / FILENAME)
        print("SHA512", digest, OUT / FILENAME)


if __name__ == "__main__":
    build()
