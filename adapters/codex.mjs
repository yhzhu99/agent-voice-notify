import fs from "node:fs";
import path from "node:path";
import {
  HOME,
  hasOurMarker,
  hookCommand,
  readHooksFile,
  stripOurGroups,
  writeHooksFile,
} from "./common.mjs";

const FILE = path.join(HOME, ".codex", "hooks.json");
const CONFIG = path.join(HOME, ".codex", "config.toml");

function trustCount() {
  try {
    const text = fs.readFileSync(CONFIG, "utf8");
    return (text.match(/hooks\.json:stop:\d+:\d+/gu) || []).length;
  } catch {
    return 0;
  }
}

export const codex = {
  agent: "codex",
  label: "Codex",
  file: FILE,
  install({ port, dryRun }) {
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    const data = readHooksFile(FILE);
    const hooks = data.hooks && typeof data.hooks === "object" ? data.hooks : (data.hooks = {});
    const groups = stripOurGroups(hooks.Stop);
    groups.push({
      hooks: [{ type: "command", command: hookCommand("codex", port), timeout: 10 }],
    });
    hooks.Stop = groups;
    writeHooksFile(FILE, data);

    const stopGroups = hooks.Stop.length;
    const trusted = trustCount();
    const note = trusted < stopGroups ? "Codex 首次运行需在 /hooks 里批准一次" : "";
    return { agent: this.agent, installed: true, file: FILE, note };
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
    const installed = hasOurMarker(FILE);
    const data = readHooksFile(FILE);
    const groups = data.hooks?.Stop?.length || 0;
    const trusted = trustCount();
    return {
      agent: this.agent,
      label: this.label,
      installed,
      file: FILE,
      note: installed && trusted < groups ? "需在 Codex /hooks 批准" : "",
    };
  },
};
