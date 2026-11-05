import fs from "node:fs";
import { LOG_FILE, ensureHome } from "./paths.mjs";

let writes = 0;

function rotateIfNeeded() {
  writes += 1;
  if (writes % 200 !== 0) return;
  try {
    const stat = fs.statSync(LOG_FILE);
    if (stat.size < 5 * 1024 * 1024) return;
    fs.renameSync(LOG_FILE, `${LOG_FILE}.1`);
  } catch {
    // Missing file or a concurrent rotation: either way the next write recreates it.
  }
}

export function logLine(level, message) {
  ensureHome();
  const line = `${new Date().toISOString()} [${level}] ${message}\n`;
  try {
    fs.appendFileSync(LOG_FILE, line);
    rotateIfNeeded();
  } catch {
    // Logging must never take the daemon down.
  }
  if (process.env.AVN_VERBOSE || level === "ERROR") {
    process.stderr.write(line);
  }
}

export const log = {
  info: (message) => logLine("INFO", message),
  warn: (message) => logLine("WARN", message),
  error: (message) => logLine("ERROR", message),
  debug: (message) => {
    if (process.env.AVN_VERBOSE) logLine("DEBUG", message);
  },
};
