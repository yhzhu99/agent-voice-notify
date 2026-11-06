import fs from "node:fs";
import path from "node:path";

export function readJson(file, fallback = null) {
  try {
    return JSON.parse(fs.readFileSync(file, "utf8"));
  } catch {
    return fallback;
  }
}

export function writeJsonAtomic(file, value) {
  const temporary = `${file}.${process.pid}.tmp`;
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(temporary, `${JSON.stringify(value, null, 2)}\n`, "utf8");
  fs.renameSync(temporary, file);
}

export function basenameAny(value) {
  const cleaned = String(value || "").replace(/[\\/]+$/u, "");
  return path.win32.basename(cleaned);
}

export function toWindowsPath(value, distro = process.env.WSL_DISTRO_NAME) {
  const text = String(value || "");
  if (!text.startsWith("/") || text.startsWith("//")) return text;
  if (!distro) return text;
  return `//wsl.localhost/${distro}${text}`;
}

export function detectProject(cwd, { distro = process.env.WSL_DISTRO_NAME, aliases = {} } = {}) {
  const original = String(cwd || "").trim();
  if (!original) return "unknown";

  let dir = toWindowsPath(original, distro);
  for (let depth = 0; depth < 16; depth += 1) {
    if (fs.existsSync(path.win32.join(dir, ".git"))) {
      const name = basenameAny(dir);
      return aliases[name] || name;
    }
    const parent = path.win32.dirname(dir);
    if (!parent || parent === dir || parent === ".") break;
    dir = parent;
  }

  const name = basenameAny(original);
  return aliases[name] || name || "unknown";
}

export function formatDuration(ms) {
  const total = Math.max(0, Math.round(Number(ms || 0) / 1000));
  if (total < 60) return `${total} 秒`;
  const minutes = Math.floor(total / 60);
  const seconds = total % 60;
  return seconds ? `${minutes} 分 ${seconds} 秒` : `${minutes} 分钟`;
}

export function clamp(value, minimum, maximum) {
  const number = Number(value);
  if (!Number.isFinite(number)) return minimum;
  return Math.min(maximum, Math.max(minimum, number));
}

export function firstString(...values) {
  for (const value of values) {
    if (typeof value === "string" && value.trim()) return value.trim();
    if (typeof value === "number" && Number.isFinite(value)) return String(value);
  }
  return "";
}

export function readTail(file, maxBytes = 512 * 1024) {
  try {
    const stat = fs.statSync(file);
    const length = Math.min(stat.size, maxBytes);
    const start = stat.size - length;
    const descriptor = fs.openSync(file, "r");
    try {
      const buffer = Buffer.alloc(length);
      fs.readSync(descriptor, buffer, 0, length, start);
      return buffer.toString("utf8");
    } finally {
      fs.closeSync(descriptor);
    }
  } catch {
    return "";
  }
}

export function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export function isQuestion(text) {
  return /[?？]\s*$/u.test(String(text || ""));
}

export function stripAnsi(text) {
  return String(text || "").replace(/\u001b\[[0-9;]*m/gu, "");
}
