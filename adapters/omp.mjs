import fs from "node:fs";
import path from "node:path";
import { HOME, skip } from "./common.mjs";

const DIR = path.join(HOME, ".omp", "agent");
const FILE = path.join(DIR, "hooks", "post", "agent-voice-notify.ts");

function extensionSource(port) {
  return `const ENDPOINT = "http://127.0.0.1:${port}/api/event?agent=omp";

export default function agentVoiceNotify(pi) {
  pi.on("session_stop", async (event, ctx) => {
    try {
      await fetch(ENDPOINT, {
        method: "POST",
        headers: { "content-type": "application/json" },
        signal: AbortSignal.timeout(1200),
        body: JSON.stringify({
          payload: {
            hook_event_name: "session_stop",
            session_id: event?.session_id,
            turn_id: event?.turn_id,
            cwd: ctx?.cwd,
            last_assistant_message: event?.last_assistant_message,
            transcript_path: event?.session_file,
          },
        }),
      });
    } catch {
      // Notification delivery must never affect the agent turn.
    }
  });
}
`;
}

export const omp = {
  agent: "omp",
  label: "OMP",
  file: FILE,
  install({ port, dryRun }) {
    if (!fs.existsSync(DIR)) return skip(this.agent, FILE, "OMP 未安装在这台 Windows 上");
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    fs.mkdirSync(path.dirname(FILE), { recursive: true });
    fs.writeFileSync(FILE, extensionSource(port), "utf8");
    return { agent: this.agent, installed: true, file: FILE };
  },
  uninstall() {
    const existed = fs.existsSync(FILE);
    if (existed) fs.rmSync(FILE, { force: true });
    return { agent: this.agent, removed: existed, file: FILE };
  },
  status() {
    return { agent: this.agent, label: this.label, installed: fs.existsSync(FILE), file: FILE };
  },
};
