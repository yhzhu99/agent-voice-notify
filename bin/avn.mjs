#!/usr/bin/env node
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { spawn, spawnSync } from "node:child_process";
import { pathToFileURL } from "node:url";
import { parseArgs } from "node:util";
import { loadConfig } from "../src/config.mjs";
import { CONFIG_FILE, HOOK_LOG_FILE, PID_FILE, ROOT, ensureHome } from "../src/paths.mjs";
import { readJson, writeJsonAtomic } from "../src/util.mjs";

function stableNodePath() {
  try {
    return fs.realpathSync(process.execPath);
  } catch {
    return process.execPath;
  }
}

function launcherPath() {
  return path.join(ROOT, "agent-voice-notify.exe");
}

function writeLauncherConfig(port) {
  writeJsonAtomic(path.join(ROOT, "launcher.json"), {
    node: stableNodePath(),
    entry: path.join(ROOT, "bin", "avn.mjs"),
    port,
  });
}

function buildLauncher() {
  const exe = launcherPath();
  const source = path.join(ROOT, "launcher", "AgentVoiceNotify.cs");
  const icon = path.join(ROOT, "assets", "agent-voice-notify.ico");
  const script = path.join(ROOT, "scripts", "build-launcher.ps1");
  if (!fs.existsSync(source)) return false;
  if (
    fs.existsSync(exe)
    && fs.existsSync(icon)
    && fs.statSync(exe).mtimeMs >= fs.statSync(source).mtimeMs
    && fs.statSync(exe).mtimeMs >= fs.statSync(icon).mtimeMs
  ) {
    return true;
  }
  const result = spawnSync(
    "powershell.exe",
    ["-NoProfile", "-ExecutionPolicy", "Bypass", "-File", script],
    { stdio: "inherit", windowsHide: true },
  );
  return result.status === 0 && fs.existsSync(exe);
}

function removeScheduledTask() {
  spawnSync(
    "powershell.exe",
    [
      "-NoProfile",
      "-Command",
      "Get-ScheduledTask -TaskName 'Agent Voice Notify' -ErrorAction SilentlyContinue | ForEach-Object { Stop-ScheduledTask -TaskName $_.TaskName -ErrorAction SilentlyContinue; Unregister-ScheduledTask -TaskName $_.TaskName -Confirm:$false }",
    ],
    { stdio: "ignore", windowsHide: true },
  );
}

function killLauncher() {
  spawnSync("taskkill.exe", ["/IM", "agent-voice-notify.exe", "/F"], {
    stdio: "ignore",
    windowsHide: true,
  });
}

function daemonUrl() {
  if (process.env.AVN_URL) return process.env.AVN_URL.replace(/\/+$/u, "");
  const config = readJson(CONFIG_FILE, null);
  return `http://127.0.0.1:${config?.port || 38472}`;
}

function requestJson(base, method, pathname, body, timeoutMs = 2000) {
  const target = new URL(pathname, base);
  const payload = body === undefined ? null : Buffer.from(JSON.stringify(body), "utf8");
  return new Promise((resolve, reject) => {
    const request = http.request(
      {
        hostname: target.hostname,
        port: target.port || 80,
        path: `${target.pathname}${target.search}`,
        method,
        headers: payload
          ? { "content-type": "application/json", "content-length": payload.length }
          : {},
        timeout: timeoutMs,
      },
      (response) => {
        const chunks = [];
        response.on("data", (chunk) => chunks.push(chunk));
        response.on("end", () => {
          const text = Buffer.concat(chunks).toString("utf8");
          let parsed = null;
          try {
            parsed = text ? JSON.parse(text) : null;
          } catch {
            parsed = text;
          }
          resolve({ status: response.statusCode, body: parsed });
        });
      },
    );
    request.on("timeout", () => request.destroy(new Error("timeout")));
    request.on("error", reject);
    request.end(payload || undefined);
  });
}

function readStdin(timeoutMs = 1500) {
  if (process.stdin.isTTY) return Promise.resolve("");
  return new Promise((resolve) => {
    let data = "";
    const timer = setTimeout(() => resolve(data), timeoutMs);
    process.stdin.setEncoding("utf8");
    process.stdin.on("data", (chunk) => {
      data += chunk;
    });
    process.stdin.on("end", () => {
      clearTimeout(timer);
      resolve(data);
    });
    process.stdin.on("error", () => {
      clearTimeout(timer);
      resolve(data);
    });
  });
}

function appendHookLog(message) {
  try {
    ensureHome();
    fs.appendFileSync(
      HOOK_LOG_FILE,
      `${new Date().toISOString()} ${message}\n`,
    );
  } catch {
    // The agent hook must stay silent even when logging fails.
  }
}

async function hookCommand(values) {
  const agent = String(values.agent || process.env.AVN_AGENT || "unknown").toLowerCase();
  const base = String(values.url || daemonUrl()).replace(/\/+$/u, "");
  const distro = String(values.distro || process.env.AVN_WSL_DISTRO || process.env.WSL_DISTRO_NAME || "");
  const cwd = values.cwd || process.env.AVN_CWD || "";
  const text = await readStdin();

  let payload = {};
  if (text.trim()) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = { message: text, hook_event_name: values.event || "" };
    }
  }

  const query = new URLSearchParams({ agent });
  if (distro) query.set("distro", distro);
  if (values.event) query.set("event", values.event);

  try {
    await requestJson(
      base,
      "POST",
      `/api/event?${query}`,
      { payload, cwd: cwd || undefined, distro: distro || undefined, event: values.event || undefined },
      1200,
    );
  } catch (error) {
    appendHookLog(`${agent} ${error.message}`);
  }

  process.stdout.write("{}\n");
  process.exit(0);
}

async function statusCommand(values) {
  const base = String(values.url || daemonUrl()).replace(/\/+$/u, "");
  try {
    const { body } = await requestJson(base, "GET", "/api/status", undefined, 3000);
    if (values.json) {
      process.stdout.write(`${JSON.stringify(body, null, 2)}\n`);
      return;
    }
    const uptime = Math.round((body.uptime || 0) / 1000);
    process.stdout.write(`daemon   ${body.ok ? "ok" : "down"}  pid=${body.pid}  port=${body.port}  uptime=${uptime}s\n`);
    process.stdout.write(`speech   ${body.tts?.engine || "idle"}${body.tts?.error ? `  last-error=${body.tts.error}` : ""}\n`);
    process.stdout.write(`queue    ${body.queue?.size ?? 0}\n`);
    for (const adapter of body.agents || []) {
      if (adapter.agent) {
        process.stdout.write(
          `hook     ${adapter.agent.padEnd(8)} ${adapter.installed ? "installed" : "missing"}${adapter.note ? `  ${adapter.note}` : ""}\n`,
        );
      }
    }
  } catch (error) {
    process.stderr.write(`daemon unreachable at ${base}: ${error.message}\n`);
    process.exitCode = 1;
  }
}

async function installCommand(values) {
  const config = loadConfig();
  const port = Number(values.port || config.port || 38472);
  const agents = values.agents
    ? String(values.agents).split(",").map((item) => item.trim()).filter(Boolean)
    : null;

  const { installAdapters } = await import("../adapters/index.mjs");
  const results = await installAdapters({
    agents,
    port,
    wsl: process.platform === "win32" && !values["no-wsl"],
    dryRun: Boolean(values["dry-run"]),
  });
  for (const result of results) {
    const state = result.installed ? "installed" : result.skipped ? "skipped" : "failed";
    process.stdout.write(`${String(result.agent || result.scope || "adapter").padEnd(10)} ${state}  ${result.file || ""}${result.note ? `  ${result.note}` : ""}\n`);
    if (result.output) {
      for (const line of String(result.output).split(/\r?\n/u).filter(Boolean)) {
        process.stdout.write(`  ${line}\n`);
      }
    }
    if (result.error) process.stdout.write(`  ${result.error}\n`);
  }

  if (process.platform === "win32") {
    if (values["dry-run"]) return;
    writeLauncherConfig(port);
    const exe = launcherPath();
    const start = () => {
      const child = spawn(exe, ["--startup"], { detached: true, stdio: "ignore", windowsHide: true });
      child.unref();
    };

    removeScheduledTask();
    killLauncher();
    await stopCommand();
    if (!buildLauncher()) {
      process.stderr.write("launcher build failed; restarting the previous launcher\n");
      if (fs.existsSync(exe)) start();
      return;
    }

    if (values["no-autostart"]) {
      start();
      return;
    }

    spawnSync(exe, ["--install-autostart"], { stdio: "ignore", windowsHide: true });
    start();
    process.stdout.write("tray launcher installed: double-click agent-voice-notify.exe to open the console\n");
  }
}

async function uninstallCommand(values) {
  const { uninstallAdapters } = await import("../adapters/index.mjs");
  const results = await uninstallAdapters({ wsl: process.platform === "win32" && !values["no-wsl"] });
  for (const result of results) {
    process.stdout.write(`${String(result.agent || result.scope || "adapter").padEnd(10)} ${result.removed ? "removed" : "absent"}  ${result.file || ""}\n`);
  }

  if (process.platform === "win32") {
    const exe = launcherPath();
    if (fs.existsSync(exe)) {
      spawnSync(exe, ["--remove-autostart"], { stdio: "ignore", windowsHide: true });
    }
    removeScheduledTask();
    killLauncher();
    await stopCommand();
  }
}

async function stopCommand() {
  if (process.platform === "win32") killLauncher();
  const text = fs.existsSync(PID_FILE) ? fs.readFileSync(PID_FILE, "utf8").trim() : "";
  const target = Number(text);
  if (!target) {
    process.stdout.write("daemon is not running\n");
    return;
  }
  if (process.platform === "win32") {
    await new Promise((resolve) => {
      const child = spawn("taskkill.exe", ["/PID", String(target), "/F"], { stdio: "ignore", windowsHide: true });
      child.on("close", resolve);
      child.on("error", resolve);
    });
  } else {
    try {
      process.kill(target, "SIGTERM");
    } catch {
      // Already gone.
    }
  }
  try {
    fs.unlinkSync(PID_FILE);
  } catch {
    // Already gone.
  }
  process.stdout.write(`stopped ${target}\n`);
}

async function main() {
  const { values, positionals } = parseArgs({
    args: process.argv.slice(2),
    allowPositionals: true,
    options: {
      agent: { type: "string" },
      url: { type: "string" },
      event: { type: "string" },
      cwd: { type: "string" },
      distro: { type: "string" },
      port: { type: "string" },
      agents: { type: "string" },
      json: { type: "boolean" },
      "no-wsl": { type: "boolean" },
      "dry-run": { type: "boolean" },
      "no-autostart": { type: "boolean" },
      help: { type: "boolean", short: "h" },
    },
  });

  const command = positionals.shift() || (values.help ? "help" : "status");

  if (command === "hook") return hookCommand(values);
  if (command === "daemon") {
    const config = loadConfig();
    const { startDaemon } = await import("../src/daemon.mjs");
    await startDaemon({ port: values.port ? Number(values.port) : config.port });
    return;
  }
  if (command === "status") return statusCommand(values);
  if (command === "install") return installCommand(values);
  if (command === "uninstall") return uninstallCommand(values);
  if (command === "stop") return stopCommand();

  const base = String(values.url || daemonUrl()).replace(/\/+$/u, "");
  if (command === "notify") {
    const text = positionals.join(" ").trim() || (await readStdin());
    const { status, body } = await requestJson(base, "POST", "/api/notify", { text }, 3000);
    process.stdout.write(`${status} ${JSON.stringify(body)}\n`);
    return;
  }
  if (command === "speak" || command === "test") {
    const text = positionals.join(" ").trim();
    const { status, body } = await requestJson(base, "POST", "/api/test", text ? { text } : {}, 3000);
    process.stdout.write(`${status} ${JSON.stringify(body)}\n`);
    return;
  }
  if (command === "pause") {
    const minutes = Number(positionals[0] || 30);
    const { body } = await requestJson(base, "POST", "/api/pause", { minutes }, 3000);
    process.stdout.write(`${JSON.stringify(body)}\n`);
    return;
  }
  if (command === "resume") {
    const { body } = await requestJson(base, "POST", "/api/pause", { minutes: 0 }, 3000);
    process.stdout.write(`${JSON.stringify(body)}\n`);
    return;
  }
  if (command === "events") {
    const limit = Number(positionals[0] || 20);
    const { body } = await requestJson(base, "GET", `/api/events?limit=${limit}`, undefined, 3000);
    process.stdout.write(`${JSON.stringify(body, null, 2)}\n`);
    return;
  }
  if (command === "config") {
    const { body } = await requestJson(base, "GET", "/api/config", undefined, 3000);
    process.stdout.write(`${JSON.stringify(body, null, 2)}\n`);
    return;
  }
  if (command === "open") {
    const child = spawn("cmd.exe", ["/c", "start", "", base], { detached: true, stdio: "ignore", windowsHide: true });
    child.unref();
    return;
  }
  if (command === "version") {
    const pkg = JSON.parse(fs.readFileSync(path.join(ROOT, "package.json"), "utf8"));
    process.stdout.write(`${pkg.version}\n`);
    return;
  }

  process.stdout.write(`agent-voice-notify ${command}\n\n`);
  process.stdout.write("commands:\n");
  process.stdout.write("  daemon                 run the notification daemon in the foreground\n");
  process.stdout.write("  status [--json]        show daemon, queue, TTS and hook status\n");
  process.stdout.write("  install [--no-wsl]     install hooks for detected agents and autostart\n");
  process.stdout.write("  uninstall              remove hooks and autostart\n");
  process.stdout.write("  hook --agent <id>      read a hook payload from stdin and enqueue it\n");
  process.stdout.write("  notify <text>          speak arbitrary text through the daemon\n");
  process.stdout.write("  speak <text>           alias of notify\n");
  process.stdout.write("  pause [minutes]        pause notifications\n");
  process.stdout.write("  resume                 resume notifications\n");
  process.stdout.write("  events [limit]         print recent events\n");
  process.stdout.write("  config                 print the live configuration\n");
  process.stdout.write("  open                   open the web console\n");
  process.stdout.write("  stop                   stop the daemon\n");
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((error) => {
    process.stderr.write(`${error.stack || error.message}\n`);
    process.exit(1);
  });
}
