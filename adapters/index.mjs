import { claude } from "./claude.mjs";
import { codex } from "./codex.mjs";
import { copilot } from "./copilot.mjs";
import { gemini } from "./gemini.mjs";
import { omp } from "./omp.mjs";
import { opencode } from "./opencode.mjs";
import { installWsl, uninstallWsl, wslStatus } from "./wsl.mjs";

const WINDOWS_ADAPTERS = [codex, claude, gemini, copilot, omp, opencode];

function failure(adapter, error) {
  return {
    agent: adapter.agent,
    installed: false,
    file: adapter.file,
    error: error?.message || String(error),
  };
}

export async function installAdapters({ agents = null, port, wsl = process.platform === "win32", dryRun = false } = {}) {
  const results = [];
  for (const adapter of WINDOWS_ADAPTERS) {
    if (agents?.length && !agents.includes(adapter.agent)) continue;
    try {
      results.push(adapter.install({ port, dryRun }));
    } catch (error) {
      results.push(failure(adapter, error));
    }
  }

  if (wsl) {
    try {
      results.push(installWsl({ port, agents, dryRun }));
    } catch (error) {
      results.push({ scope: "wsl", installed: false, file: "~/.local/bin/avn", error: error.message });
    }
  }
  return results;
}

export async function uninstallAdapters({ wsl = process.platform === "win32" } = {}) {
  const results = [];
  for (const adapter of WINDOWS_ADAPTERS) {
    try {
      results.push(adapter.uninstall());
    } catch (error) {
      results.push({ agent: adapter.agent, removed: false, file: adapter.file, error: error.message });
    }
  }
  if (wsl) {
    try {
      results.push(uninstallWsl());
    } catch (error) {
      results.push({ scope: "wsl", removed: false, error: error.message });
    }
  }
  return results;
}

export async function inspectAdapters() {
  const statuses = WINDOWS_ADAPTERS.map((adapter) => {
    try {
      return adapter.status();
    } catch (error) {
      return { agent: adapter.agent, installed: false, file: adapter.file, error: error.message };
    }
  });
  if (process.platform === "win32") {
    try {
      statuses.push(await wslStatus());
    } catch (error) {
      statuses.push({ scope: "wsl", label: "WSL", installed: false, error: error.message });
    }
  }
  return statuses;
}
