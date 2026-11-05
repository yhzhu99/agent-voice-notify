import fs from "node:fs";
import path from "node:path";
import {
  HOME,
  NODE,
  hasOurMarker,
  hookArgs,
  readHooksFile,
  skip,
  stripOurGroups,
  writeHooksFile,
} from "./common.mjs";

const DIR = path.join(HOME, ".claude");
const FILE = path.join(DIR, "settings.json");

export const claude = {
  agent: "claude",
  label: "Claude",
  file: FILE,
  install({ port, dryRun }) {
    if (!fs.existsSync(DIR)) return skip(this.agent, FILE, "Claude Code 未安装在这台 Windows 上");
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    const data = readHooksFile(FILE);
    const hooks = data.hooks && typeof data.hooks === "object" ? data.hooks : (data.hooks = {});
    const groups = stripOurGroups(hooks.Stop);
    groups.push({
      hooks: [
        {
          type: "command",
          command: NODE,
          args: hookArgs("claude", port),
          timeout: 10,
        },
      ],
    });
    hooks.Stop = groups;
    writeHooksFile(FILE, data);
    return { agent: this.agent, installed: true, file: FILE };
  },
  uninstall() {
    if (!fs.existsSync(FILE)) return { agent: this.agent, removed: false, file: FILE };
    const data = readHooksFile(FILE);
    if (data.hooks && Array.isArray(data.hooks.Stop)) {
      data.hooks.Stop = stripOurGroups(data.hooks.Stop);
      writeHooksFile(FILE, data);
    }
    return { agent: this.agent, removed: true, file: FILE };
  },
  status() {
    return { agent: this.agent, label: this.label, installed: hasOurMarker(FILE), file: FILE };
  },
};
