import fs from "node:fs";
import path from "node:path";
import {
  HOME,
  hasOurMarker,
  hookCommand,
  readHooksFile,
  skip,
  stripOurGroups,
  writeHooksFile,
} from "./common.mjs";

const DIR = path.join(HOME, ".gemini");
const FILE = path.join(DIR, "settings.json");

export const gemini = {
  agent: "gemini",
  label: "Gemini",
  file: FILE,
  install({ port, dryRun }) {
    if (!fs.existsSync(DIR)) return skip(this.agent, FILE, "Gemini CLI 未安装在这台 Windows 上");
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    const data = readHooksFile(FILE);
    const hooks = data.hooks && typeof data.hooks === "object" ? data.hooks : (data.hooks = {});
    const groups = stripOurGroups(hooks.AfterAgent);
    groups.push({
      hooks: [
        {
          type: "command",
          name: "agent-voice-notify",
          command: hookCommand("gemini", port),
          timeout: 5000,
        },
      ],
    });
    hooks.AfterAgent = groups;
    writeHooksFile(FILE, data);
    return { agent: this.agent, installed: true, file: FILE };
  },
  uninstall() {
    if (!fs.existsSync(FILE)) return { agent: this.agent, removed: false, file: FILE };
    const data = readHooksFile(FILE);
    if (data.hooks && Array.isArray(data.hooks.AfterAgent)) {
      data.hooks.AfterAgent = stripOurGroups(data.hooks.AfterAgent);
      writeHooksFile(FILE, data);
    }
    return { agent: this.agent, removed: true, file: FILE };
  },
  status() {
    return { agent: this.agent, label: this.label, installed: hasOurMarker(FILE), file: FILE };
  },
};
