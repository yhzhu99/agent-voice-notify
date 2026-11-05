import { execFile, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { promisify } from "node:util";
import { ROOT } from "../src/paths.mjs";

const execFileAsync = promisify(execFile);
let statusCache = { at: 0, value: null };

export function toWslPath(winPath) {
  const text = String(winPath || "");
  const match = /^([A-Za-z]):[\\/](.*)$/u.exec(text);
  if (!match) return text.replace(/\\/gu, "/");
  return `/mnt/${match[1].toLowerCase()}/${match[2].replace(/\\/gu, "/")}`;
}

function runWsl(args, timeout = 120000) {
  return spawnSync("wsl.exe", args, {
    encoding: "utf8",
    timeout,
    windowsHide: true,
  });
}

export function installWsl({ port, agents, dryRun }) {
  const script = path.join(ROOT, "scripts", "install-wsl.sh");
  let nodePath = process.execPath;
  try {
    nodePath = fs.realpathSync(process.execPath);
  } catch {
    // Keep the original path.
  }
  const args = [
    "-e",
    "bash",
    toWslPath(script),
    "--node",
    toWslPath(nodePath),
    "--entry",
    path.join(ROOT, "bin", "avn.mjs").replace(/\\/gu, "/"),
    "--port",
    String(port),
  ];
  if (agents?.length) args.push("--agents", agents.join(","));
  if (dryRun) args.push("--dry-run");

  const result = runWsl(args);
  const output = `${result.stdout || ""}${result.stderr || ""}`.trim();
  if (dryRun) {
    return { scope: "wsl", installed: false, skipped: true, file: "~/.local/bin/avn", note: "dry-run", output };
  }
  return {
    scope: "wsl",
    installed: result.status === 0,
    file: "~/.local/bin/avn",
    note: result.status === 0 ? "Windows 与 WSL 共用同一 daemon" : "WSL 安装失败",
    output,
    error: result.status === 0 ? "" : output || `exit ${result.status}`,
  };
}

export function uninstallWsl() {
  const script = path.join(ROOT, "scripts", "install-wsl.sh");
  const result = runWsl(["-e", "bash", toWslPath(script), "--uninstall"]);
  return {
    scope: "wsl",
    removed: result.status === 0,
    file: "~/.local/bin/avn",
    output: `${result.stdout || ""}${result.stderr || ""}`.trim(),
  };
}

export async function wslStatus() {
  if (Date.now() - statusCache.at < 60000 && statusCache.value) return statusCache.value;
  let value;
  try {
    const { stdout } = await execFileAsync(
      "wsl.exe",
      ["-e", "sh", "-lc", 'test -x "$HOME/.local/bin/avn" && echo yes || echo no'],
      { timeout: 5000, windowsHide: true },
    );
    value = {
      scope: "wsl",
      label: "WSL",
      installed: String(stdout || "").trim() === "yes",
      file: "~/.local/bin/avn",
    };
  } catch {
    value = { scope: "wsl", label: "WSL", installed: false, file: "~/.local/bin/avn", note: "WSL 不可用" };
  }
  statusCache = { at: Date.now(), value };
  return value;
}
