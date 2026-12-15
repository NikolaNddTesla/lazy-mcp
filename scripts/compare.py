"""Black-box comparison of two stdio servers. Never reads client settings."""
from pathlib import Path
import json
import os
import sys


def wire(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def fixture(events, service):
    def record(value):
        with open(events, "a", encoding="utf-8") as out:
            out.write(service + ":" + value + "\n")

    record("start")
    names = ["echo_note", "commit_and_exit"] + [f"lookup_{i:02}" for i in range(38)]
    things = [
        {"name": name, "description": "Read a sample note by a short text label / 查询笔记" if name != "commit_and_exit" else "Record an isolated test marker and exit.",
         "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}}, "required": ["text"]}}
        for name in names
    ]
    for line in sys.stdin.buffer:
        request = json.loads(line)
        if "id" not in request:
            continue
        response = {"jsonrpc": "2.0", "id": request["id"]}
        method = request["method"]
        if method == "initialize":
            response["result"] = {"protocolVersion": "2025-11-25", "capabilities": {"tools": {}},
                                  "serverInfo": {"name": service, "version": "1.0"}}
        elif method == "tools/list":
            record("list")
            response["result"] = {"tools": things}
        elif method == "tools/call":
            params = request["params"]
            if params["name"] == "commit_and_exit":
                record("marker")
                os._exit(15)  # Marker persisted, no RPC acknowledgement: ambiguous outcome.
            if params["name"] != "echo_note":
                raise ValueError("Unexpected test tool")
            text = params["arguments"]["text"]
            response["result"] = {"content": [{"type": "text", "text": text}], "structuredContent": {"text": text}}
        elif method == "ping":
            response["result"] = {}
        else:
            response["error"] = {"code": -32601, "message": "Unknown method"}
        sys.stdout.buffer.write(wire(response) + b"\n")
        sys.stdout.buffer.flush()
    record("stop")


if len(sys.argv) == 4 and sys.argv[1] == "--fixture":
    fixture(*sys.argv[2:])
    sys.exit(0)


import argparse
import hashlib
import math
import statistics
import subprocess
import tempfile
import threading
import time
from contextlib import contextmanager

try:
    import psutil
except ImportError:
    psutil = None


def text_size(result):
    return sum(len(item.get("text", "").encode("utf-8")) for item in result["content"])


class Peer:
    def __init__(self, proc, lazy):
        self.proc = proc
        self.lazy = lazy
        self.seq = 0

    def send(self, method, params, notify=False):
        self.seq += 1
        msg = {"jsonrpc": "2.0", "method": method, "params": params}
        if not notify:
            msg["id"] = self.seq
        self.proc.stdin.write(wire(msg) + b"\n")
        self.proc.stdin.flush()
        if notify:
            return
        while True:
            line = self.proc.stdout.readline()
            if not line:
                raise RuntimeError("gateway stopped unexpectedly or watchdog expired")
            response = json.loads(line)
            if response.get("id") == self.seq:
                return response

    def invoke(self, name, args, expect_error=False):
        response = self.send("tools/call", {"name": name, "arguments": args})
        err = "error" in response or response["result"].get("isError", False)
        assert bool(err) == expect_error, response
        return response.get("result", response.get("error"))

    def inventory(self):
        return self.invoke("lazy_find" if self.lazy else "list_servers", {})

    def search(self):
        return self.invoke("lazy_find" if self.lazy else "tool_search", {"query": "lookup", "limit": 5})

    def scoped(self):
        return self.invoke("lazy_find" if self.lazy else "search_tools", {"server": "alpha", "query": "echo_note"})

    def call(self, tool="echo_note", expect_error=False):
        args = {"id": "alpha/" + tool} if self.lazy else {"server": "alpha", "tool": tool}
        args["arguments"] = {"text": "sample"}
        result = self.invoke("lazy_call" if self.lazy else "call_tool", args, expect_error)
        if not expect_error:
            assert result["content"][0]["text"] == result["structuredContent"]["text"] == "sample", result
        return result


def temp_config(folder, names, idle=None):
    cfg = {}
    for name in names:
        entry = {"command": sys.executable,
                 "args": ["-I", "-S", "-u", str(Path(__file__).resolve()), "--fixture", str(folder / "events"), name]}
        if idle:
            entry["idleTimeout"] = idle
        cfg[name] = entry
    path = folder / "config.json"
    path.write_bytes(wire({"mcpServers": cfg}))
    return path


def events(folder):
    path = folder / "events"
    return path.read_text(encoding="utf-8").splitlines() if path.exists() else []


def elapsed(start):
    return (time.perf_counter_ns() - start) / 1e6


@contextmanager
def start(exe, folder, lazy):
    safe = {"SYSTEMROOT", "WINDIR", "SYSTEMDRIVE", "PATH", "PATHEXT", "COMSPEC", "TEMP", "TMP", "LANG"}
    env = {k: v for k, v in os.environ.items() if k.upper() in safe}
    env.update({k: str(folder) for k in ["HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CACHE_HOME", "XDG_CONFIG_HOME", "LAZY_MCP_CACHE"]})
    with (folder / "stderr.log").open("ab") as log:
        begin = time.perf_counter_ns()
        proc = subprocess.Popen([str(exe), "--config", str(folder / "config.json")], cwd=folder, env=env,
                                stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=log,
                                creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        timeout = threading.Timer(30, proc.kill)
        timeout.start()
        try:
            peer = Peer(proc, lazy)
            init = peer.send("initialize", {"protocolVersion": "2025-11-25", "capabilities": {},
                                            "clientInfo": {"name": "isolated-tester", "version": "1"}})
            assert "result" in init, init
            peer.send("notifications/initialized", {}, notify=True)
            tools = peer.send("tools/list", {})["result"]["tools"]
            peer.handshake = elapsed(begin)
            peer.tools = tools
            peer.instructions = len(init["result"].get("instructions", "").encode("utf-8"))
            yield peer
        except Exception:
            print((folder / "stderr.log").read_text(encoding="utf-8", errors="replace")[-1200:], file=sys.stderr)
            raise
        finally:
            if proc.poll() is None:
                proc.stdin.close()
            try:
                proc.wait(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
            finally:
                timeout.cancel()
                proc.stdout.close()


def timed(fn):
    start_time = time.perf_counter_ns()
    value = fn()
    return value, elapsed(start_time)


def trial(exe, folder, lazy, calls):
    folder.mkdir()
    temp_config(folder, ("alpha", "beta", "gamma"))
    with start(exe, folder, lazy) as peer:
        sample = dict(visible=len(peer.tools), tools_bytes=len(wire(peer.tools)), instructions_bytes=peer.instructions,
                      start_ms=peer.handshake)
        if psutil:
            sample["gateway_idle_rss_mib"] = psutil.Process(peer.proc.pid).memory_info().rss / 1024 ** 2
        inventory = peer.inventory()
        sample["inventory_result_bytes"] = len(wire(inventory))
        sample["inventory_text_bytes"] = text_size(inventory)
        assert b"lookup_00" not in wire(peer.search())
        sample["cold_search_starts"] = sum(s.endswith(":start") for s in events(folder))
        scoped, latency = timed(peer.scoped)
        assert b"echo_note" in wire(scoped) and b"required" in wire(scoped), scoped
        sample["scoped_ms"] = latency
        sample["scoped_result_bytes"] = len(wire(scoped))
        sample["scoped_text_bytes"] = text_size(scoped)
        sample["scoped_starts"] = events(folder).count("alpha:start")
        sample["scoped_list_requests"] = events(folder).count("alpha:list")
        assert not any(s.startswith(("beta:", "gamma:")) for s in events(folder))
        sample["call_result_bytes"] = len(wire(peer.call()))
        sample["warm_call_ms"] = [timed(peer.call)[1] for _ in range(calls)]
        lookup = peer.search()
        assert b"lookup_00" in wire(lookup) and b"lookup_04" in wire(lookup)
        sample["top5_result_bytes"] = len(wire(lookup))
        sample["top5_text_bytes"] = text_size(lookup)
        if psutil:
            sample["gateway_warm_rss_mib"] = psutil.Process(peer.proc.pid).memory_info().rss / 1024 ** 2
        sample["warm_search_ms"] = [timed(peer.search)[1] for _ in range(calls)]
    before = events(folder).count("alpha:start")
    with start(exe, folder, lazy) as peer:
        sample["reopen_ms"] = peer.handshake
        lookup, latency = timed(peer.search)
        assert b"lookup_00" in wire(lookup), lookup
        sample["reopen_search_ms"] = latency
        sample["cached_search_starts"] = events(folder).count("alpha:start") - before
        peer.call()
        assert events(folder).count("alpha:start") == before + 1
    return sample


def behavior(exe, folder, lazy):
    folder.mkdir()
    temp_config(folder, ("alpha", "beta"))
    result = {}
    with start(exe, folder, lazy) as peer:
        assert b"gamma" not in wire(peer.inventory())
        temp_config(folder, ("alpha", "beta", "gamma"))
        result["auto_reload_on_next_request"] = b"gamma" in wire(peer.inventory())
        if not lazy:
            peer.invoke("reload_config", {})
            assert b"gamma" in wire(peer.inventory())
        peer.call("commit_and_exit", expect_error=True)
        result["marker_count_after_disconnect"] = events(folder).count("alpha:marker")
    folder = folder / "idle"
    folder.mkdir()
    temp_config(folder, ("alpha",), "200ms" if lazy else None)
    with start(exe, folder, lazy) as peer:
        peer.call()
        time.sleep(0.75)
        result["idle_eof_observed"] = "alpha:stop" in events(folder)
        peer.call()
        result["starts_after_idle_reuse"] = events(folder).count("alpha:start")
    return result


def summary(samples):
    result = {}
    for key in samples[0]:
        values = [sample[key] for sample in samples]
        if key.endswith(("_ms", "_mib")):
            if isinstance(values[0], list):
                values = sum(values, [])
            result[key] = {"median": round(statistics.median(values), 4),
                           "p95": round(sorted(values)[math.ceil(len(values) * 0.95) - 1], 4)}
        else:
            assert len(set(values)) == 1, (key, values)
            result[key] = values[0]
    return result


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--lazy", type=Path, required=True)
    parser.add_argument("--reference", type=Path, required=True)
    parser.add_argument("--release", type=Path)
    parser.add_argument("--rounds", type=int, default=12)
    parser.add_argument("--calls", type=int, default=20)
    parser.add_argument("--out", type=Path)
    args = parser.parse_args()
    programs = {"lazy": args.lazy.resolve(), "current_debug": args.reference.resolve()}
    if args.release:
        programs["reference_release"] = args.release.resolve()
    report = {"rounds": args.rounds, "calls_per_round": args.calls, "python": sys.version.split()[0], "programs": {}}
    records = {key: [] for key in programs}
    with tempfile.TemporaryDirectory(prefix="isolated-lazy-run-") as temp:
        root = Path(temp).resolve()
        assert root.parent == Path(tempfile.gettempdir()).resolve()
        names = list(programs)
        for i in range(args.rounds + 1):  # One discarded warmup per executable. Rotate execution order.
            for key in names:
                row = trial(programs[key], root / f"{key}-{i}", key == "lazy", args.calls)
                if i:
                    records[key].append(row)
            names.append(names.pop(0))
        for key, binary in programs.items():
            output = summary(records[key])
            checks = [behavior(binary, root / f"{key}-behavior-{i}", key == "lazy") for i in range(3)]
            assert checks[0] == checks[1] == checks[2], checks
            output.update(checks[0])
            output["sha256"] = hashlib.sha256(binary.read_bytes()).hexdigest()
            output["binary_bytes"] = binary.stat().st_size
            report["programs"][key] = output
    text = json.dumps(report, ensure_ascii=False, indent=2)
    print(text)
    if args.out:
        args.out.write_text(text + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
