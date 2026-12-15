#!/usr/bin/env node
"use strict";

const { spawn } = require("node:child_process");
const { join } = require("node:path");
const { arch, platform } = process;
const manifest = require("./package.json");

if (!manifest.os.includes(platform) || !manifest.cpu.includes(arch)) {
  console.error(`${manifest.name}: unsupported platform ${platform}-${arch}`);
  process.exit(1);
}

// The native CLI owns stdin/stdout. Never write launcher output to the MCP stream.
const target = platform + "-" + arch + (platform === "win32" ? ".exe" : "");
const executable = join(__dirname, "native", "lazy-mcp-" + target);
const child = spawn(executable, process.argv.slice(2), {
  stdio: "inherit",
  windowsHide: true,
});
const signals = ["SIGINT", "SIGTERM", "SIGHUP"];
const forward = (signal) => {
  if (child.exitCode === null && child.signalCode === null) child.kill(signal);
};
for (const signal of signals) process.on(signal, forward);
child.once("error", (error) => {
  console.error(`${manifest.name}: cannot run ${executable}: ${error.message}`);
  process.exitCode = 1;
});
child.once("close", (code, signal) => {
  for (const name of signals) process.off(name, forward);
  if (signal && platform !== "win32") process.kill(process.pid, signal);
  else if (!process.exitCode) process.exitCode = code ?? 1;
});
