import fs from "node:fs";
import path from "node:path";
import { ENTRY, HOME, NODE, ensureParent, hasOurMarker, hookCommand, readHooksFile, skip } from "./common.mjs";

const DIR = path.join(HOME, ".copilot", "hooks");
const FILE = path.join(DIR, "agent-voice-notify.json");

function powershellCommand(port) {
  const quote = (value) => `'${String(value).replace(/'/gu, "''")}'`;
  return `& ${quote(NODE)} ${quote(ENTRY)} hook --agent copilot --url http://127.0.0.1:${port}`;
}

export const copilot = {
  agent: "copilot",
  label: "Copilot",
  file: FILE,
  install({ port, dryRun }) {
    if (!fs.existsSync(path.dirname(DIR))) {
      return skip(this.agent, FILE, "Copilot CLI 未安装在这台 Windows 上");
    }
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    const data = readHooksFile(FILE);
    data.version = 1;
    data.hooks = data.hooks && typeof data.hooks === "object" ? data.hooks : {};
    data.hooks.agentStop = [
      process.platform === "win32"
        ? {
            type: "command",
            powershell: powershellCommand(port),
            timeoutSec: 5,
          }
        : {
            type: "command",
            command: hookCommand("copilot", port),
            timeoutSec: 5,
          },
    ];
    ensureParent(FILE);
    fs.writeFileSync(FILE, `${JSON.stringify(data, null, 2)}\n`, "utf8");
    return { agent: this.agent, installed: true, file: FILE };
  },
  uninstall() {
    const existed = fs.existsSync(FILE);
    if (existed) fs.rmSync(FILE, { force: true });
    return { agent: this.agent, removed: existed, file: FILE };
  },
  status() {
    return { agent: this.agent, label: this.label, installed: hasOurMarker(FILE), file: FILE };
  },
};
