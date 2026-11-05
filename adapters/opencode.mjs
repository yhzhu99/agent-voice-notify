import fs from "node:fs";
import path from "node:path";
import os from "node:os";
import { skip } from "./common.mjs";

const DIR = path.join(os.homedir(), ".config", "opencode");
const FILE = path.join(DIR, "plugins", "agent-voice-notify.js");

function pluginSource(port) {
  return `const ENDPOINT = "http://127.0.0.1:${port}/api/event?agent=opencode";

function lastAssistantText(messages) {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message?.info?.role !== "assistant") continue;
    const text = (message.parts || [])
      .filter((part) => part?.type === "text" && part.text)
      .map((part) => part.text)
      .join("\\n")
      .trim();
    if (text) return text;
  }
  return "";
}

export const AgentVoiceNotify = async ({ client, directory }) => {
  return {
    event: async ({ event }) => {
      if (event.type !== "session.idle") return;
      const sessionID = event.properties?.sessionID;
      if (!sessionID) return;

      let message = "";
      try {
        const result = await client.session.messages({ path: { id: sessionID } });
        const messages = result?.data ?? result ?? [];
        message = lastAssistantText(Array.isArray(messages) ? messages : []);
      } catch {
        // The notification is still useful without a summary.
      }

      try {
        await fetch(ENDPOINT, {
          method: "POST",
          headers: { "content-type": "application/json" },
          signal: AbortSignal.timeout(1200),
          body: JSON.stringify({
            payload: {
              hook_event_name: "session.idle",
              session_id: sessionID,
              cwd: directory,
              last_assistant_message: message,
            },
          }),
        });
      } catch {
        // Notification delivery must never affect the agent turn.
      }
    },
  };
};
`;
}

export const opencode = {
  agent: "opencode",
  label: "OpenCode",
  file: FILE,
  install({ port, dryRun }) {
    if (!fs.existsSync(DIR)) return skip(this.agent, FILE, "OpenCode 未安装在这台 Windows 上");
    if (dryRun) return { agent: this.agent, installed: false, skipped: true, file: FILE, note: "dry-run" };
    fs.mkdirSync(path.dirname(FILE), { recursive: true });
    fs.writeFileSync(FILE, pluginSource(port), "utf8");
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
