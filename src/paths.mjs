import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const ROOT_DIR = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

export const HOME = process.env.AVN_HOME
  ? path.resolve(process.env.AVN_HOME)
  : path.join(os.homedir(), ".agent-voice-notify");
export const CONFIG_FILE = path.join(HOME, "config.json");
export const EVENTS_FILE = path.join(HOME, "events.jsonl");
export const LOG_DIR = path.join(HOME, "log");
export const LOG_FILE = path.join(LOG_DIR, "daemon.log");
export const HOOK_LOG_FILE = path.join(LOG_DIR, "hook.log");
export const PID_FILE = path.join(HOME, "daemon.pid");
export const WEB_DIR = path.join(ROOT_DIR, "web");
export const SAPI_SCRIPT = path.join(ROOT_DIR, "scripts", "tts-sapi.ps1");
export const ROOT = ROOT_DIR;

export function ensureHome() {
  fs.mkdirSync(LOG_DIR, { recursive: true });
}
