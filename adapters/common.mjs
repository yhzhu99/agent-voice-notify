import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { ROOT } from "../src/paths.mjs";
import { readJson, writeJsonAtomic } from "../src/util.mjs";

export const NODE = (() => {
  try {
    return fs.realpathSync(process.execPath);
  } catch {
    return process.execPath;
  }
})();
export const ENTRY = path.join(ROOT, "bin", "avn.mjs");
export const HOME = os.homedir();

export function hookCommand(agent, port) {
  return `"${NODE}" "${ENTRY}" hook --agent ${agent} --url http://127.0.0.1:${port}`;
}

export function hookArgs(agent, port) {
  return [ENTRY, "hook", "--agent", agent, "--url", `http://127.0.0.1:${port}`];
}

export function isOurHandler(handler) {
  if (!handler || typeof handler !== "object") return false;
  const blob = JSON.stringify(handler);
  return blob.includes("avn.mjs") || blob.includes("agent-voice-notify");
}

export function stripOurGroups(groups) {
  return (Array.isArray(groups) ? groups : []).filter((group) => {
    if (isOurHandler(group)) return false;
    return !(Array.isArray(group?.hooks) && group.hooks.some(isOurHandler));
  });
}

export function hasOurMarker(file) {
  try {
    return fs.readFileSync(file, "utf8").includes("avn.mjs")
      || fs.readFileSync(file, "utf8").includes("agent-voice-notify");
  } catch {
    return false;
  }
}

export function readHooksFile(file) {
  const data = readJson(file, null);
  return data && typeof data === "object" ? data : {};
}

export function ensureParent(file) {
  fs.mkdirSync(path.dirname(file), { recursive: true });
}

export function writeHooksFile(file, data) {
  ensureParent(file);
  writeJsonAtomic(file, data);
}

export function homeFile(...parts) {
  return path.join(HOME, ...parts);
}

export function skip(agent, file, reason) {
  return { agent, installed: false, skipped: true, file, note: reason };
}
