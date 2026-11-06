import { CONFIG_FILE, ensureHome } from "./paths.mjs";
import { readJson, writeJsonAtomic } from "./util.mjs";

export const AGENT_LABELS = Object.freeze({
  agy: "Antigravity",
  claude: "Claude",
  codex: "Codex",
  commandcode: "CommandCode",
  copilot: "Copilot",
  devin: "Devin",
  droid: "Droid",
  dsh: "DSH",
  gemini: "Gemini",
  grok: "Grok",
  kimi: "Kimi",
  omp: "OMP",
  opencode: "OpenCode",
  pi: "Pi",
  zcode: "ZCode",
  zed: "Zed",
});

export const DEFAULT_CONFIG = Object.freeze({
  enabled: true,
  pausedUntil: 0,
  volume: 70,
  rate: 0,
  engine: "auto",
  voice: "zh-CN-XiaoxiaoNeural",
  sapiVoice: "Microsoft Huihui Desktop",
  macVoice: "Ting-Ting",
  verbosity: "standard",
  trigger: "every_turn",
  minDurationSec: 20,
  coalesceMs: 2500,
  maxChars: 120,
  summary: {
    mode: "deepseek",
    apiKey: "",
    baseUrl: "https://api.deepseek.com",
    model: "deepseek-flash",
    maxChars: 36,
    timeoutMs: 8000,
  },
  notify: {
    completed: true,
    blocked: true,
    error: true,
  },
  quietHours: {
    enabled: false,
    start: "23:00",
    end: "08:00",
  },
  projectAliases: {},
});

function isPlainObject(value) {
  return value !== null && typeof value === "object" && !Array.isArray(value);
}

export function mergeConfig(base, patch) {
  if (!isPlainObject(patch)) return structuredClone(base);
  const result = structuredClone(base);
  for (const [key, value] of Object.entries(patch)) {
    if (value === undefined) continue;
    if (isPlainObject(value) && isPlainObject(result[key])) {
      result[key] = mergeConfig(result[key], value);
    } else {
      result[key] = value;
    }
  }
  return result;
}

export function loadConfig() {
  ensureHome();
  const existing = readJson(CONFIG_FILE, null);
  if (!existing) {
    const config = structuredClone(DEFAULT_CONFIG);
    writeJsonAtomic(CONFIG_FILE, config);
    return config;
  }
  const merged = mergeConfig(DEFAULT_CONFIG, existing);
  const clean = {};
  for (const key of Object.keys(DEFAULT_CONFIG)) clean[key] = merged[key];
  if (JSON.stringify(clean) !== JSON.stringify(existing)) {
    writeJsonAtomic(CONFIG_FILE, clean);
  }
  return clean;
}

export function saveConfig(config) {
  writeJsonAtomic(CONFIG_FILE, config);
  return config;
}

export function sanitizeConfigPatch(patch) {
  const allowed = new Set(Object.keys(DEFAULT_CONFIG));
  const clean = {};
  for (const [key, value] of Object.entries(patch || {})) {
    if (allowed.has(key)) clean[key] = value;
  }
  if ("volume" in clean) clean.volume = Number(clean.volume);
  if ("rate" in clean) clean.rate = Number(clean.rate);
  if ("minDurationSec" in clean) clean.minDurationSec = Number(clean.minDurationSec);
  if ("coalesceMs" in clean) clean.coalesceMs = Number(clean.coalesceMs);
  if ("maxChars" in clean) clean.maxChars = Number(clean.maxChars);
  if ("pausedUntil" in clean) clean.pausedUntil = Number(clean.pausedUntil);
  return clean;
}

export function agentLabel(agent, distro = "") {
  const base = AGENT_LABELS[String(agent || "").toLowerCase()] || String(agent || "Agent");
  return distro ? `${base} WSL` : base;
}
