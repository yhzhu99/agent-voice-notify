#!/usr/bin/env bash
set -euo pipefail

NODE=""
ENTRY=""
PORT="38472"
AGENTS=""
DRY=0
UNINSTALL=0

while [ $# -gt 0 ]; do
  case "$1" in
    --node) NODE="$2"; shift 2 ;;
    --entry) ENTRY="$2"; shift 2 ;;
    --port) PORT="$2"; shift 2 ;;
    --agents) AGENTS="$2"; shift 2 ;;
    --dry-run) DRY=1; shift ;;
    --uninstall) UNINSTALL=1; shift ;;
    *) shift ;;
  esac
done

BIN_DIR="$HOME/.local/bin"
WRAPPER="$BIN_DIR/avn"

want_agent() {
  local name="$1"
  if [ -n "$AGENTS" ]; then
    case ",$AGENTS," in *",$name,"*) return 0 ;; *) return 1 ;; esac
  fi
  return 0
}

remove_json() {
  local file="$1" event="$2"
  [ -f "$file" ] || return 0
  FILE="$file" EVENT="$event" python3 - <<'PY'
import json, os
path = os.environ['FILE']
event = os.environ['EVENT']
with open(path) as handle:
    data = json.load(handle)
hooks = data.get('hooks')
if not isinstance(hooks, dict):
    hooks = {}
groups = hooks.get(event)
if not isinstance(groups, list):
    groups = []

def ours(handler):
    blob = json.dumps(handler, ensure_ascii=False)
    return 'avn.mjs' in blob or 'agent-voice-notify' in blob or '.local/bin/avn' in blob

groups = [group for group in groups if not (isinstance(group, dict) and any(ours(h) for h in group.get('hooks', []))) and not ours(group)]
hooks[event] = groups
data['hooks'] = hooks
with open(path, 'w') as handle:
    json.dump(data, handle, ensure_ascii=False, indent=2)
    handle.write('\n')
PY
}

remove_agy_hook() {
  local file="$HOME/.gemini/config/hooks.json"
  [ -f "$file" ] || return 0
  FILE="$file" python3 - <<'PY'
import json, os
path = os.environ['FILE']
with open(path) as handle:
    data = json.load(handle)
data.pop('agent-voice-notify', None)
with open(path, 'w') as handle:
    json.dump(data, handle, ensure_ascii=False, indent=2)
    handle.write('\n')
PY
}

merge_json() {
  local file="$1" event="$2" command="$3" timeout="$4" name="$5"
  FILE="$file" EVENT="$event" COMMAND="$command" TIMEOUT="$timeout" NAME="$name" python3 - <<'PY'
import json, os
path = os.environ['FILE']
event = os.environ['EVENT']
command = os.environ['COMMAND']
timeout = int(os.environ['TIMEOUT'])
name = os.environ.get('NAME', '')

data = {}
if os.path.exists(path) and os.path.getsize(path) > 0:
    with open(path) as handle:
        data = json.load(handle)
hooks = data.get('hooks')
if not isinstance(hooks, dict):
    hooks = {}
groups = hooks.get(event)
if not isinstance(groups, list):
    groups = []

def ours(handler):
    blob = json.dumps(handler, ensure_ascii=False)
    return 'avn.mjs' in blob or 'agent-voice-notify' in blob or '.local/bin/avn' in blob

groups = [group for group in groups if not (isinstance(group, dict) and any(ours(h) for h in group.get('hooks', []))) and not ours(group)]
handler = {'type': 'command', 'command': command, 'timeout': timeout}
if name:
    handler['name'] = name
groups.append({'hooks': [handler]})
hooks[event] = groups
data['hooks'] = hooks
os.makedirs(os.path.dirname(path) or '.', exist_ok=True)
with open(path, 'w') as handle:
    json.dump(data, handle, ensure_ascii=False, indent=2)
    handle.write('\n')
PY
}

if [ "$UNINSTALL" = 1 ]; then
  remove_json "$HOME/.claude/settings.json" Stop
  remove_json "$HOME/.codex/hooks.json" Stop
  remove_json "$HOME/.gemini/settings.json" AfterAgent
  remove_agy_hook
  rm -f "$HOME/.copilot/hooks/agent-voice-notify.json"
  rm -f "$HOME/.omp/agent/hooks/post/agent-voice-notify.ts"
  rm -f "$HOME/.config/opencode/plugins/agent-voice-notify.js"
  rm -f "$HOME/.pi/agent/extensions/agent-voice-notify.ts"
  rm -f "$WRAPPER"
  echo "WSL hooks removed"
  exit 0
fi

if [ "$DRY" = 1 ]; then
  echo "dry-run: wrapper $WRAPPER -> $NODE $ENTRY"
  exit 0
fi

if [ -z "$NODE" ] || [ -z "$ENTRY" ]; then
  echo "missing --node or --entry" >&2
  exit 2
fi

mkdir -p "$BIN_DIR"
cat > "$WRAPPER" <<EOF
#!/bin/sh
exec "$NODE" "$ENTRY" "\$@" --distro "\${WSL_DISTRO_NAME:-}" --cwd "\$PWD"
EOF
chmod +x "$WRAPPER"

command_for() {
  local agent="$1"
  printf '"%s" hook --agent %s --url http://127.0.0.1:%s' "$WRAPPER" "$agent" "$PORT"
}

installed=0

if want_agent claude && [ -d "$HOME/.claude" ]; then
  merge_json "$HOME/.claude/settings.json" Stop "$(command_for claude)" 10 ""
  echo "claude   installed  ~/.claude/settings.json"
  installed=$((installed + 1))
fi

if want_agent codex && [ -d "$HOME/.codex" ]; then
  merge_json "$HOME/.codex/hooks.json" Stop "$(command_for codex)" 10 ""
  echo "codex    installed  ~/.codex/hooks.json (需在 Codex /hooks 批准一次)"
  installed=$((installed + 1))
fi

if want_agent gemini && [ -d "$HOME/.gemini" ]; then
  merge_json "$HOME/.gemini/settings.json" AfterAgent "$(command_for gemini)" 5000 "agent-voice-notify"
  echo "gemini   installed  ~/.gemini/settings.json"
  installed=$((installed + 1))
fi

if want_agent copilot && [ -d "$HOME/.copilot" ]; then
  mkdir -p "$HOME/.copilot/hooks"
  cat > "$HOME/.copilot/hooks/agent-voice-notify.json" <<EOF
{
  "version": 1,
  "hooks": {
    "agentStop": [
      {
        "type": "command",
        "command": "$(command_for copilot)",
        "timeoutSec": 5
      }
    ]
  }
}
EOF
  echo "copilot  installed  ~/.copilot/hooks/agent-voice-notify.json"
  installed=$((installed + 1))
fi

if want_agent agy && { command -v agy >/dev/null 2>&1 || [ -x "$HOME/.local/bin/agy" ]; }; then
  AGY_FILE="$HOME/.gemini/config/hooks.json"
  mkdir -p "$HOME/.gemini/config"
  FILE="$AGY_FILE" COMMAND="$(command_for agy) --event Stop" python3 - <<'PY'
import json, os
path = os.environ['FILE']
command = os.environ['COMMAND']
data = {}
if os.path.exists(path) and os.path.getsize(path) > 0:
    with open(path) as handle:
        data = json.load(handle)
data['agent-voice-notify'] = {
    'Stop': [
        {
            'type': 'command',
            'command': command,
            'timeout': 10,
        }
    ]
}
with open(path, 'w') as handle:
    json.dump(data, handle, ensure_ascii=False, indent=2)
    handle.write('\n')
PY
  echo "agy      installed  ~/.gemini/config/hooks.json"
  installed=$((installed + 1))
fi

if want_agent omp && [ -d "$HOME/.omp/agent" ]; then
  mkdir -p "$HOME/.omp/agent/hooks/post"
  cat > "$HOME/.omp/agent/hooks/post/agent-voice-notify.ts" <<EOF
const ENDPOINT = "http://127.0.0.1:$PORT/api/event?agent=omp";

export default function agentVoiceNotify(pi) {
  pi.on("session_stop", async (event, ctx) => {
    try {
      const distro = process.env.WSL_DISTRO_NAME || "";
      await fetch(\`\${ENDPOINT}&distro=\${encodeURIComponent(distro)}\`, {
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
EOF
  echo "omp      installed  ~/.omp/agent/hooks/post/agent-voice-notify.ts"
  installed=$((installed + 1))
fi

if want_agent pi && [ -d "$HOME/.pi/agent" ]; then
  mkdir -p "$HOME/.pi/agent/extensions"
  cat > "$HOME/.pi/agent/extensions/agent-voice-notify.ts" <<EOF
let lastMessage = "";

export default function agentVoiceNotify(pi) {
  pi.on("turn_end", async (event) => {
    const content = event?.message?.content;
    if (Array.isArray(content)) {
      lastMessage = content
        .filter((part) => part?.type === "text" && part.text)
        .map((part) => part.text)
        .join("\\n");
    } else if (typeof event?.message === "string") {
      lastMessage = event.message;
    }
  });

  pi.on("agent_settled", async (event, ctx) => {
    try {
      const distro = process.env.WSL_DISTRO_NAME || "";
      const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
      await fetch(\`http://127.0.0.1:$PORT/api/event?agent=pi&distro=\${encodeURIComponent(distro)}\`, {
        method: "POST",
        headers: { "content-type": "application/json" },
        signal: AbortSignal.timeout(1200),
        body: JSON.stringify({
          payload: {
            hook_event_name: "agent_settled",
            session_id: sessionId,
            cwd: ctx?.cwd,
            last_assistant_message: lastMessage,
          },
        }),
      });
    } catch {
      // Notification delivery must never affect the agent turn.
    }
  });
}
EOF
  echo "pi       installed  ~/.pi/agent/extensions/agent-voice-notify.ts"
  installed=$((installed + 1))
fi

if want_agent opencode && [ -d "$HOME/.config/opencode" ]; then
  mkdir -p "$HOME/.config/opencode/plugins"
  cat > "$HOME/.config/opencode/plugins/agent-voice-notify.js" <<EOF
const ENDPOINT = "http://127.0.0.1:$PORT/api/event?agent=opencode";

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
        const distro = process.env.WSL_DISTRO_NAME || "";
        await fetch(\`\${ENDPOINT}&distro=\${encodeURIComponent(distro)}\`, {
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
EOF
  echo "opencode installed  ~/.config/opencode/plugins/agent-voice-notify.js"
  installed=$((installed + 1))
fi

echo "WSL adapter written to $WRAPPER; $installed agent hook(s) updated"
