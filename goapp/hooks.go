package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func hiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	return cmd
}

type HookStatus struct {
	Agent     string `json:"agent"`
	Label     string `json:"label"`
	File      string `json:"file"`
	Installed bool   `json:"installed"`
	Note      string `json:"note"`
	LiveMode  string `json:"liveMode,omitempty"`
}

const hookMarker = "agent-voice-notify"

func homePath(parts ...string) string {
	home, _ := os.UserHomeDir()
	all := append([]string{home}, parts...)
	return filepath.Join(all...)
}

func executablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "avn"
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe
}

func hookCommand(agent string) string {
	return fmt.Sprintf("\"%s\" hook --agent %s --url http://127.0.0.1:38472 --marker %s", executablePath(), agent, hookMarker)
}

func hookCommandWithEvent(agent, event string) string {
	cmd := hookCommand(agent)
	if event != "" {
		cmd += " --event " + event
	}
	return cmd
}

func writeFileIfChanged(path string, content []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, content, perm)
}

func readJSONMap(path string) map[string]any {
	data, err := os.ReadFile(path)
	if err != nil {
		return map[string]any{}
	}
	var value map[string]any
	if json.Unmarshal(data, &value) != nil || value == nil {
		return map[string]any{}
	}
	return value
}

func writeJSONMap(path string, value map[string]any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileIfChanged(path, data, 0o644)
}

func containsMarker(value any) bool {
	data, _ := json.Marshal(value)
	blob := string(data)
	return strings.Contains(blob, hookMarker) || strings.Contains(blob, "avn.mjs") || strings.Contains(blob, ".local/bin/avn")
}

func installJSONHook(path, event, agent string, timeout int, name string) error {
	return installJSONHookCommand(path, event, hookCommand(agent), timeout, name)
}

func installJSONHookEvent(path, event, agent, eventFlag string, timeout int, name string) error {
	return installJSONHookCommand(path, event, hookCommandWithEvent(agent, eventFlag), timeout, name)
}

func installJSONHookCommand(path, event, command string, timeout int, name string) error {
	data := readJSONMap(path)
	hooks, _ := data["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	groups, _ := hooks[event].([]any)
	handler := map[string]any{
		"type":    "command",
		"command": command,
		"timeout": timeout,
	}
	if name != "" {
		handler["name"] = name
	}
	newGroup := map[string]any{"hooks": []any{handler}}
	markerCount := 0
	var markerGroup any
	for _, group := range groups {
		if containsMarker(group) {
			markerCount++
			markerGroup = group
		}
	}
	if markerCount == 1 {
		oldJSON, _ := json.Marshal(markerGroup)
		newJSON, _ := json.Marshal(newGroup)
		if bytes.Equal(oldJSON, newJSON) {
			return nil
		}
	}
	var kept []any
	for _, group := range groups {
		if !containsMarker(group) {
			kept = append(kept, group)
		}
	}
	kept = append(kept, newGroup)
	hooks[event] = kept
	data["hooks"] = hooks
	return writeJSONMap(path, data)
}

func removeJSONHook(path, event string) {
	data := readJSONMap(path)
	hooks, _ := data["hooks"].(map[string]any)
	if hooks == nil {
		return
	}
	groups, _ := hooks[event].([]any)
	var kept []any
	for _, group := range groups {
		if !containsMarker(group) {
			kept = append(kept, group)
		}
	}
	hooks[event] = kept
	data["hooks"] = hooks
	_ = writeJSONMap(path, data)
}

func hookInstalled(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	blob := string(data)
	if strings.Contains(blob, "--marker agent-voice-notify") {
		return true
	}
	if strings.HasSuffix(path, "agent-voice-notify.json") || strings.HasSuffix(path, "agent-voice-notify.ts") {
		return strings.Contains(blob, hookMarker)
	}
	return false
}

func codexNote() string {
	hooksPath := homePath(".codex", "hooks.json")
	configPath := homePath(".codex", "config.toml")
	hooksInfo, hooksErr := os.Stat(hooksPath)
	configInfo, configErr := os.Stat(configPath)
	if hooksErr != nil {
		return ""
	}
	if configErr != nil || hooksInfo.ModTime().After(configInfo.ModTime()) {
		return "hooks 已改动，需在 Codex /hooks 批准"
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return "改过 hooks 后需在 Codex /hooks 批准"
	}
	trusted := strings.Count(string(data), "hooks.json:stop:")
	hooksFile := readJSONMap(hooksPath)
	hooks, _ := hooksFile["hooks"].(map[string]any)
	groups, _ := hooks["Stop"].([]any)
	if trusted >= len(groups) {
		return ""
	}
	return "需在 Codex /hooks 批准"
}

func wslWrapperPath() string {
	return "/home/$USER/.local/bin/avn"
}

func wslExePath() string {
	exe := executablePath()
	if len(exe) >= 2 && exe[1] == ':' {
		drive := strings.ToLower(exe[:1])
		rest := strings.ReplaceAll(exe[2:], `\`, "/")
		return "/mnt/" + drive + rest
	}
	return strings.ReplaceAll(exe, `\`, "/")
}

func installWSL() {
	if runtime.GOOS != "windows" {
		return
	}
	exe := wslExePath()
	for _, distro := range wslDistros() {
		home := wslHome(distro)
		if home == "" {
			continue
		}
		wrapper := path.Join(home, ".local/bin/avn")
		wrapperWin := wslPath(distro, home, ".local/bin/avn")
		_ = os.MkdirAll(filepath.Dir(wrapperWin), 0o755)
		script := fmt.Sprintf("#!/bin/sh\nexec %q \"$@\" --distro \"${WSL_DISTRO_NAME:-}\" --cwd \"$PWD\"\n", exe)
		_ = os.WriteFile(wrapperWin, []byte(script), 0o755)
		_ = hiddenCommand("wsl.exe", "-d", distro, "-e", "chmod", "+x", wrapper).Run()

		has := func(rel string) bool {
			_, err := os.Stat(wslPath(distro, home, rel))
			return err == nil
		}
		if has(".codex") {
			_ = installWSLJSONHook(distro, home, wrapper, ".codex/hooks.json", "Stop", "codex", "", 10, "")
		}
		if has(".claude") {
			_ = installWSLJSONHook(distro, home, wrapper, ".claude/settings.json", "UserPromptSubmit", "claude", "UserPromptSubmit", 5, "")
			_ = installWSLJSONHook(distro, home, wrapper, ".claude/settings.json", "Stop", "claude", "", 10, "")
			_ = installWSLJSONHook(distro, home, wrapper, ".claude/settings.json", "SessionEnd", "claude", "SessionEnd", 5, "")
		}
		if has(".gemini") {
			_ = installWSLJSONHook(distro, home, wrapper, ".gemini/settings.json", "BeforeAgent", "gemini", "BeforeAgent", 3000, hookMarker)
			_ = installWSLJSONHook(distro, home, wrapper, ".gemini/settings.json", "AfterAgent", "gemini", "", 5000, hookMarker)
		}
		if has(".copilot") {
			data := map[string]any{"version": 1, "hooks": map[string]any{
				"userPromptSubmitted": []any{map[string]any{
					"type": "command", "command": wslHookCommandWithEvent(wrapper, "copilot", "userPromptSubmitted"), "timeoutSec": 3,
				}},
				"agentStop": []any{map[string]any{
					"type": "command", "command": wslHookCommand(wrapper, "copilot"), "timeoutSec": 5,
				}},
			}}
			_ = writeJSONMap(wslPath(distro, home, ".copilot/hooks/agent-voice-notify.json"), data)
		}
		if has(".omp/agent") {
			_ = writeFileIfChanged(wslPath(distro, home, ".omp/agent/hooks/post/agent-voice-notify.ts"), []byte(ompWSLExtension()), 0o644)
		}
		if has(".pi/agent") {
			_ = writeFileIfChanged(wslPath(distro, home, ".pi/agent/extensions/agent-voice-notify.ts"), []byte(piWSLExtension()), 0o644)
		}
		if has(".config/opencode") {
			_ = writeFileIfChanged(wslPath(distro, home, ".config/opencode/plugins/agent-voice-notify.js"), []byte(opencodeWSLExtension()), 0o644)
		}
		if has(".gemini/config") {
			_ = installAgyHook(wslPath(distro, home, ".gemini/config/hooks.json"), wslHookCommand(wrapper, "agy")+" --event Stop")
		}
	}
}

func wslHome(distro string) string {
	out, err := hiddenCommand("wsl.exe", "-d", distro, "-e", "sh", "-lc", `printf %s "$HOME"`).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func wslPath(distro, home, rel string) string {
	return `\\wsl.localhost\` + distro + strings.ReplaceAll(path.Join(home, rel), "/", `\\`)
}

func wslHookCommand(wrapper, agent string) string {
	return fmt.Sprintf("\"%s\" hook --agent %s --url http://127.0.0.1:38472 --marker %s", wrapper, agent, hookMarker)
}

func wslHookCommandWithEvent(wrapper, agent, event string) string {
	cmd := wslHookCommand(wrapper, agent)
	if event != "" {
		cmd += " --event " + event
	}
	return cmd
}

func installWSLJSONHook(distro, home, wrapper, rel, event, agent, eventFlag string, timeout int, name string) error {
	file := wslPath(distro, home, rel)
	return installJSONHookCommand(file, event, wslHookCommandWithEvent(wrapper, agent, eventFlag), timeout, name)
}

func ompWSLExtension() string {
	return `// agent-voice-notify
const ENDPOINT = "http://127.0.0.1:38472/api/event?agent=omp";

async function post(eventName, payload, timeoutMs = 450) {
  try {
    const distro = process.env.WSL_DISTRO_NAME || "";
    await fetch(ENDPOINT + "&distro=" + encodeURIComponent(distro) + "&event=" + encodeURIComponent(eventName), {
      method: "POST",
      headers: { "content-type": "application/json" },
      signal: AbortSignal.timeout(timeoutMs),
      body: JSON.stringify({ event: eventName, payload }),
    });
  } catch {
    // Notification delivery must never affect the agent turn.
  }
}

export default function agentVoiceNotify(pi) {
  pi.on("agent_start", async (event, ctx) => {
    await post("turn_start", {
      hook_event_name: "agent_start",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("turn_start", async (event, ctx) => {
    await post("turn_start", {
      hook_event_name: "turn_start",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("agent_end", async (event, ctx) => {
    await post("turn_end_silent", {
      hook_event_name: "agent_end",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("session_stop", async (event, ctx) => {
    await post("session_stop", {
      hook_event_name: "session_stop",
      session_id: event?.session_id,
      turn_id: event?.turn_id,
      cwd: ctx?.cwd,
      last_assistant_message: event?.last_assistant_message,
      transcript_path: event?.session_file,
    }, 1200);
  });
}
`
}

func piWSLExtension() string {
	return `// agent-voice-notify
let lastMessage = "";

async function post(eventName, payload, timeoutMs = 450) {
  try {
    const distro = process.env.WSL_DISTRO_NAME || "";
    await fetch("http://127.0.0.1:38472/api/event?agent=pi&distro=" + encodeURIComponent(distro) + "&event=" + encodeURIComponent(eventName), {
      method: "POST",
      headers: { "content-type": "application/json" },
      signal: AbortSignal.timeout(timeoutMs),
      body: JSON.stringify({ event: eventName, payload }),
    });
  } catch {
    // Notification delivery must never affect the agent turn.
  }
}

export default function agentVoiceNotify(pi) {
  pi.on("agent_start", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_start", { hook_event_name: "agent_start", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("turn_start", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_start", { hook_event_name: "turn_start", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("turn_end", async (event) => {
    const content = event?.message?.content;
    if (Array.isArray(content)) {
      lastMessage = content.filter((part) => part?.type === "text" && part.text).map((part) => part.text).join("\n");
    } else if (typeof event?.message === "string") {
      lastMessage = event.message;
    }
  });

  pi.on("agent_end", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_end_silent", { hook_event_name: "agent_end", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("agent_settled", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("agent_settled", {
      hook_event_name: "agent_settled",
      session_id: sessionId,
      cwd: ctx?.cwd,
      last_assistant_message: lastMessage,
    }, 1200);
  });
}
`
}

func opencodeWSLExtension() string {
	return `// agent-voice-notify
function lastAssistantText(messages) {
  for (let index = messages.length - 1; index >= 0; index -= 1) {
    const message = messages[index];
    if (message?.info?.role !== "assistant") continue;
    const text = (message.parts || []).filter((part) => part?.type === "text" && part.text).map((part) => part.text).join("\n").trim();
    if (text) return text;
  }
  return "";
}

export const AgentVoiceNotify = async ({ client, directory }) => {
  return {
    event: async ({ event }) => {
      const distro = process.env.WSL_DISTRO_NAME || "";
      if (event.type === "session.status" && event.properties?.status?.type === "busy") {
        const sessionID = event.properties?.sessionID;
        if (!sessionID) return;
        try {
          await fetch("http://127.0.0.1:38472/api/event?agent=opencode&event=turn_start&distro=" + encodeURIComponent(distro), {
            method: "POST",
            headers: { "content-type": "application/json" },
            signal: AbortSignal.timeout(450),
            body: JSON.stringify({ event: "turn_start", payload: { hook_event_name: "session.busy", session_id: sessionID, cwd: directory } }),
          });
        } catch {}
        return;
      }
      if (event.type !== "session.idle") return;
      const sessionID = event.properties?.sessionID;
      if (!sessionID) return;
      let message = "";
      try {
        const result = await client.session.messages({ path: { id: sessionID } });
        const messages = result?.data ?? result ?? [];
        message = lastAssistantText(Array.isArray(messages) ? messages : []);
      } catch {}
      try {
        await fetch("http://127.0.0.1:38472/api/event?agent=opencode&distro=" + encodeURIComponent(distro), {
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
      } catch {}
    },
  };
};
`
}

func wslDistros() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	out, err := hiddenCommand("wsl.exe", "-l", "-q").Output()
	if err != nil {
		return nil
	}
	text := strings.ReplaceAll(string(out), "\x00", "")
	var distros []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
		if line == "" || strings.HasPrefix(strings.ToLower(line), "docker-desktop") {
			continue
		}
		distros = append(distros, line)
	}
	return distros
}

var wslCache struct {
	mu       sync.Mutex
	at       time.Time
	statuses []HookStatus
}

func wslStatuses() []HookStatus {
	if runtime.GOOS != "windows" {
		return nil
	}
	wslCache.mu.Lock()
	defer wslCache.mu.Unlock()
	if !wslCache.at.IsZero() && time.Since(wslCache.at) < time.Minute {
		return append([]HookStatus(nil), wslCache.statuses...)
	}
	var statuses []HookStatus
	for _, distro := range wslDistros() {
		statuses = append(statuses, wslAgentStatuses(distro)...)
	}
	wslCache.at = time.Now()
	wslCache.statuses = statuses
	return append([]HookStatus(nil), statuses...)
}

func invalidateWSLStatus() {
	wslCache.mu.Lock()
	wslCache.at = time.Time{}
	wslCache.statuses = nil
	wslCache.mu.Unlock()
}

func wslAgentStatuses(distro string) []HookStatus {
	script := `wrapper=no
[ -x "$HOME/.local/bin/avn" ] && wrapper=yes
echo "wrapper=$wrapper"
has() {
  if [ -f "$1" ] && grep -qs 'agent-voice-notify\|\.local/bin/avn' "$1"; then echo yes; else echo no; fi
}
check() {
  name=$1; dir=$2; bin=$3; file=$4
  if [ -d "$dir" ] || command -v "$bin" >/dev/null 2>&1; then
    echo "$name=yes:$(has "$file")"
  fi
}
check codex "$HOME/.codex" codex "$HOME/.codex/hooks.json"
check claude "$HOME/.claude" claude "$HOME/.claude/settings.json"
check gemini "$HOME/.gemini" gemini "$HOME/.gemini/settings.json"
check copilot "$HOME/.copilot" copilot "$HOME/.copilot/hooks/agent-voice-notify.json"
check omp "$HOME/.omp" omp "$HOME/.omp/agent/hooks/post/agent-voice-notify.ts"
check agy "$HOME/.gemini/config" agy "$HOME/.gemini/config/hooks.json"
check opencode "$HOME/.config/opencode" opencode "$HOME/.config/opencode/plugins/agent-voice-notify.js"
check pi "$HOME/.pi" pi "$HOME/.pi/agent/extensions/agent-voice-notify.ts"`

	out, err := hiddenCommand("wsl.exe", "-d", distro, "-e", "sh", "-lc", script).Output()
	if err != nil {
		return []HookStatus{{Agent: "wsl:" + distro, Label: "WSL", File: "~/.local/bin/avn", Note: distro, Installed: false}}
	}

	wrapper := false
	var agents []HookStatus
	for _, line := range strings.Split(string(out), "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), "=", 2)
		if len(parts) != 2 {
			continue
		}
		if parts[0] == "wrapper" {
			wrapper = parts[1] == "yes"
			continue
		}
		state := strings.SplitN(parts[1], ":", 2)
		if state[0] != "yes" {
			continue
		}
		agents = append(agents, HookStatus{
			Agent:     "wsl:" + distro + ":" + parts[0],
			Label:     agentLabel(parts[0]),
			File:      agentHookFile(parts[0]),
			Note:      distro,
			Installed: len(state) > 1 && state[1] == "yes",
		})
	}

	statuses := []HookStatus{{
		Agent:     "wsl",
		Label:     "包装器",
		File:      "~/.local/bin/avn",
		Note:      distro,
		Installed: wrapper,
	}}
	return append(statuses, agents...)
}

func agentLabel(agent string) string {
	if name := agentLabels[agent]; name != "" {
		return name
	}
	return agent
}

func agentHookFile(agent string) string {
	switch agent {
	case "codex":
		return "~/.codex/hooks.json"
	case "claude":
		return "~/.claude/settings.json"
	case "gemini":
		return "~/.gemini/settings.json"
	case "copilot":
		return "~/.copilot/hooks/agent-voice-notify.json"
	case "omp":
		return "~/.omp/agent/hooks/post/agent-voice-notify.ts"
	case "agy":
		return "~/.gemini/config/hooks.json"
	case "opencode":
		return "~/.config/opencode/plugins/agent-voice-notify.js"
	case "pi":
		return "~/.pi/agent/extensions/agent-voice-notify.ts"
	}
	return ""
}

func ompExtension() string {
	return `// agent-voice-notify
const ENDPOINT = "http://127.0.0.1:38472/api/event?agent=omp";

async function post(eventName, payload, timeoutMs = 450) {
  try {
    await fetch(ENDPOINT + "&event=" + encodeURIComponent(eventName), {
      method: "POST",
      headers: { "content-type": "application/json" },
      signal: AbortSignal.timeout(timeoutMs),
      body: JSON.stringify({ event: eventName, payload }),
    });
  } catch {
    // Notification delivery must never affect the agent turn.
  }
}

export default function agentVoiceNotify(pi) {
  pi.on("agent_start", async (event, ctx) => {
    await post("turn_start", {
      hook_event_name: "agent_start",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("turn_start", async (event, ctx) => {
    await post("turn_start", {
      hook_event_name: "turn_start",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("agent_end", async (event, ctx) => {
    await post("turn_end_silent", {
      hook_event_name: "agent_end",
      session_id: event?.session_id || ctx?.sessionManager?.getSessionId?.() || "",
      cwd: ctx?.cwd,
    });
  });

  pi.on("session_stop", async (event, ctx) => {
    await post("session_stop", {
      hook_event_name: "session_stop",
      session_id: event?.session_id,
      turn_id: event?.turn_id,
      cwd: ctx?.cwd,
      last_assistant_message: event?.last_assistant_message,
      transcript_path: event?.session_file,
    }, 1200);
  });
}
`
}

func piLocalExtension() string {
	return `// agent-voice-notify
let lastMessage = "";

async function post(eventName, payload, timeoutMs = 450) {
  try {
    await fetch("http://127.0.0.1:38472/api/event?agent=pi&event=" + encodeURIComponent(eventName), {
      method: "POST",
      headers: { "content-type": "application/json" },
      signal: AbortSignal.timeout(timeoutMs),
      body: JSON.stringify({ event: eventName, payload }),
    });
  } catch {
    // Notification delivery must never affect the agent turn.
  }
}

export default function agentVoiceNotify(pi) {
  pi.on("agent_start", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_start", { hook_event_name: "agent_start", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("turn_start", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_start", { hook_event_name: "turn_start", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("turn_end", async (event) => {
    const content = event?.message?.content;
    if (Array.isArray(content)) {
      lastMessage = content.filter((part) => part?.type === "text" && part.text).map((part) => part.text).join("\n");
    } else if (typeof event?.message === "string") {
      lastMessage = event.message;
    }
  });

  pi.on("agent_end", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("turn_end_silent", { hook_event_name: "agent_end", session_id: sessionId, cwd: ctx?.cwd });
  });

  pi.on("agent_settled", async (event, ctx) => {
    const sessionId = ctx?.sessionManager?.getSessionId?.() || "";
    await post("agent_settled", {
      hook_event_name: "agent_settled",
      session_id: sessionId,
      cwd: ctx?.cwd,
      last_assistant_message: lastMessage,
    }, 1200);
  });
}
`
}

func installOMP() {
	dir := homePath(".omp", "agent")
	path := filepath.Join(dir, "hooks", "post", "agent-voice-notify.ts")
	_ = writeFileIfChanged(path, []byte(ompExtension()), 0o644)
}

func piLocalDirExists() bool {
	info, err := os.Stat(homePath(".pi", "agent"))
	return err == nil && info.IsDir()
}

func installPiLocal() {
	if !piLocalDirExists() {
		return
	}
	path := homePath(".pi", "agent", "extensions", "agent-voice-notify.ts")
	_ = writeFileIfChanged(path, []byte(piLocalExtension()), 0o644)
}

func zcodeConfigPath() string {
	return homePath(".zcode", "cli", "config.json")
}

func installZCodeHook() {
	file := zcodeConfigPath()
	data := readJSONMap(file)
	hooks, _ := data["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	hooks["enabled"] = true
	events, _ := hooks["events"].(map[string]any)
	if events == nil {
		events = map[string]any{}
	}
	groups, _ := events["Stop"].([]any)
	markerCount := 0
	for _, group := range groups {
		if containsMarker(group) {
			markerCount++
		}
	}
	if markerCount == 1 && hooks["enabled"] == true {
		return
	}
	var kept []any
	for _, group := range groups {
		if !containsMarker(group) {
			kept = append(kept, group)
		}
	}
	handler := map[string]any{
		"type":    "command",
		"command": hookCommand("zcode"),
		"timeout": 10,
		"enabled": true,
	}
	kept = append(kept, map[string]any{"hooks": []any{handler}})
	events["Stop"] = kept
	hooks["events"] = events
	data["hooks"] = hooks
	_ = writeJSONMap(file, data)
}

func removeZCodeHook() {
	file := zcodeConfigPath()
	if _, err := os.Stat(file); err != nil {
		return
	}
	data := readJSONMap(file)
	hooks, _ := data["hooks"].(map[string]any)
	if hooks == nil {
		return
	}
	events, _ := hooks["events"].(map[string]any)
	if events == nil {
		return
	}
	groups, _ := events["Stop"].([]any)
	var kept []any
	for _, group := range groups {
		if !containsMarker(group) {
			kept = append(kept, group)
		}
	}
	events["Stop"] = kept
	hooks["events"] = events
	data["hooks"] = hooks
	_ = writeJSONMap(file, data)
}

func codexNotifyCommand() []string {
	return []string{
		executablePath(), "hook", "--agent", "codex", "--url", "http://127.0.0.1:38472", "--marker", hookMarker,
	}
}

func formatTOMLStringArray(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		value = strings.ReplaceAll(value, `\`, `\\`)
		value = strings.ReplaceAll(value, `"`, `\"`)
		quoted[i] = `"` + value + `"`
	}
	return "notify = [ " + strings.Join(quoted, ", ") + " ]"
}

type textSpan struct {
	start int
	end   int
}

// findTopLevelNotifySpans finds every top-level `notify = [...]` assignment (single- or multi-line)
// before the first TOML [table] header, respecting quoted strings so embedded `]` never truncates a match.
func findTopLevelNotifySpans(text string) []textSpan {
	var spans []textSpan
	i := 0
	n := len(text)
	for i < n {
		lineStart := i
		for i < n && (text[i] == ' ' || text[i] == '\t') {
			i++
		}
		if i < n && text[i] == '[' {
			break // entered first [table] section
		}
		if strings.HasPrefix(text[i:], "notify") {
			j := i + len("notify")
			for j < n && (text[j] == ' ' || text[j] == '\t') {
				j++
			}
			if j < n && text[j] == '=' {
				j++
				for j < n && (text[j] == ' ' || text[j] == '\t') {
					j++
				}
				if j < n && text[j] == '[' {
					depth := 0
					inDouble := false
					inSingle := false
					escaped := false
					k := j
					for k < n {
						ch := text[k]
						if inDouble {
							if escaped {
								escaped = false
							} else if ch == '\\' {
								escaped = true
							} else if ch == '"' {
								inDouble = false
							}
						} else if inSingle {
							if ch == '\'' {
								inSingle = false
							}
						} else {
							switch ch {
							case '"':
								inDouble = true
							case '\'':
								inSingle = true
							case '[':
								depth++
							case ']':
								depth--
								if depth == 0 {
									k++
									for k < n && (text[k] == ' ' || text[k] == '\t' || text[k] == '\r') {
										k++
									}
									if k < n && text[k] == '\n' {
										k++
									}
									spans = append(spans, textSpan{start: lineStart, end: k})
									i = k
									goto nextLine
								}
							}
						}
						k++
					}
				}
			}
		}
		for i < n && text[i] != '\n' {
			i++
		}
		if i < n {
			i++
		}
	nextLine:
	}
	return spans
}

func parseTOMLStringArray(raw string) []string {
	idx := strings.IndexByte(raw, '[')
	if idx < 0 {
		return nil
	}
	s := raw[idx+1:]
	var out []string
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			var b strings.Builder
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i++
					switch s[i] {
					case '"', '\\':
						b.WriteByte(s[i])
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					case 'r':
						b.WriteByte('\r')
					default:
						b.WriteByte('\\')
						b.WriteByte(s[i])
					}
				} else if s[i] == '"' {
					break
				} else {
					b.WriteByte(s[i])
				}
				i++
			}
			out = append(out, b.String())
		case '\'':
			start := i + 1
			i++
			for i < len(s) && s[i] != '\'' {
				i++
			}
			out = append(out, s[start:i])
		case ']':
			return out
		}
	}
	return out
}

func isComputerUseNotify(elems []string) bool {
	if len(elems) == 0 {
		return false
	}
	lower := strings.ToLower(elems[0])
	return strings.Contains(lower, "skycomputeruseclient") || strings.Contains(lower, "codex-computer-use")
}

func upsertCodexNotify(data []byte, cmd []string) []byte {
	text := string(data)
	spans := findTopLevelNotifySpans(text)
	desired := cmd
	for _, sp := range spans {
		elems := parseTOMLStringArray(text[sp.start:sp.end])
		if isComputerUseNotify(elems) {
			// Preserve Codex Computer Use wrapper and chain agent-voice-notify via --previous-notify.
			var base []string
			for i := 0; i < len(elems); i++ {
				if elems[i] == "--previous-notify" {
					i++ // skip old chained payload
					continue
				}
				base = append(base, elems[i])
			}
			prevJSON, _ := json.Marshal(cmd)
			desired = append(base, "--previous-notify", string(prevJSON))
			break
		}
	}
	line := formatTOMLStringArray(desired) + "\n"
	if len(spans) == 0 {
		return append([]byte(line), data...)
	}
	var out strings.Builder
	cursor := 0
	for idx, sp := range spans {
		out.WriteString(text[cursor:sp.start])
		if idx == 0 {
			out.WriteString(line)
		}
		cursor = sp.end
	}
	out.WriteString(text[cursor:])
	return []byte(out.String())
}

func setCodexNotify() {
	file := homePath(".codex", "config.toml")
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	next := upsertCodexNotify(data, codexNotifyCommand())
	if bytes.Equal(next, data) {
		return
	}
	_ = os.WriteFile(file, next, 0o644)
}

func agyHooksPath() string {
	return homePath(".gemini", "config", "hooks.json")
}

func installAgyHook(path, command string) error {
	data := readJSONMap(path)
	preCmd := strings.Replace(command, "--event Stop", "--event PreInvocation", 1)
	if preCmd == command {
		preCmd = command + " --event PreInvocation"
	}
	entry := map[string]any{
		"PreInvocation": []any{
			map[string]any{
				"type":    "command",
				"command": preCmd,
				"timeout": 3,
			},
		},
		"Stop": []any{
			map[string]any{
				"type":    "command",
				"command": command,
				"timeout": 10,
			},
		},
	}
	if existing, ok := data[hookMarker]; ok {
		oldJSON, _ := json.Marshal(existing)
		newJSON, _ := json.Marshal(entry)
		if bytes.Equal(oldJSON, newJSON) {
			return nil
		}
	}
	data[hookMarker] = entry
	return writeJSONMap(path, data)
}

func InstallHooks() []HookStatus {
	// Keep Codex hooks.json Stop entry untouched (preserves /hooks trust hash) and
	// preserve multiline Computer Use notify in config.toml; Codex live status is probed read-only.
	_ = installJSONHook(homePath(".codex", "hooks.json"), "Stop", "codex", 10, "")
	setCodexNotify()
	_ = installJSONHookEvent(homePath(".claude", "settings.json"), "UserPromptSubmit", "claude", "UserPromptSubmit", 5, "")
	_ = installJSONHook(homePath(".claude", "settings.json"), "Stop", "claude", 10, "")
	_ = installJSONHookEvent(homePath(".claude", "settings.json"), "SessionEnd", "claude", "SessionEnd", 5, "")
	_ = installJSONHookEvent(homePath(".gemini", "settings.json"), "BeforeAgent", "gemini", "BeforeAgent", 3000, hookMarker)
	_ = installJSONHook(homePath(".gemini", "settings.json"), "AfterAgent", "gemini", 5000, hookMarker)
	_ = installAgyHook(agyHooksPath(), hookCommand("agy")+" --event Stop")

	copilotStart := map[string]any{"type": "command", "command": hookCommandWithEvent("copilot", "userPromptSubmitted"), "timeoutSec": 3}
	copilotStop := map[string]any{"type": "command", "command": hookCommand("copilot"), "timeoutSec": 5}
	if runtime.GOOS == "windows" {
		escapedExe := strings.ReplaceAll(executablePath(), "'", "''")
		copilotStart = map[string]any{
			"type":       "command",
			"powershell": fmt.Sprintf("& '%s' 'hook' '--agent' 'copilot' '--url' 'http://127.0.0.1:38472' '--marker' '%s' '--event' 'userPromptSubmitted'", escapedExe, hookMarker),
			"timeoutSec": 3,
		}
		copilotStop = map[string]any{
			"type":       "command",
			"powershell": fmt.Sprintf("& '%s' 'hook' '--agent' 'copilot' '--url' 'http://127.0.0.1:38472' '--marker' '%s'", escapedExe, hookMarker),
			"timeoutSec": 5,
		}
	}
	data := map[string]any{
		"version": 1,
		"hooks": map[string]any{
			"userPromptSubmitted": []any{copilotStart},
			"agentStop":           []any{copilotStop},
		},
	}
	_ = writeJSONMap(homePath(".copilot", "hooks", "agent-voice-notify.json"), data)
	installOMP()
	installPiLocal()
	installZCodeHook()
	installWSL()
	invalidateWSLStatus()
	return HookStatuses()
}

func HookStatuses() []HookStatus {
	var statuses []HookStatus
	codex := HookStatus{Agent: "codex", Label: "Codex", File: homePath(".codex", "hooks.json"), LiveMode: "结束 Hook + 实时探测"}
	codex.Installed = hookInstalled(codex.File)
	if codex.Installed {
		codex.Note = codexNote()
	}
	statuses = append(statuses, codex)

	claude := HookStatus{Agent: "claude", Label: "Claude", File: homePath(".claude", "settings.json"), LiveMode: "启停 Hook"}
	claude.Installed = hookInstalled(claude.File)
	statuses = append(statuses, claude)

	gemini := HookStatus{Agent: "gemini", Label: "Gemini", File: homePath(".gemini", "settings.json"), LiveMode: "启停 Hook"}
	gemini.Installed = hookInstalled(gemini.File)
	statuses = append(statuses, gemini)

	agy := HookStatus{Agent: "agy", Label: "Antigravity", File: agyHooksPath(), LiveMode: "启停 Hook"}
	agy.Installed = hookInstalled(agy.File)
	statuses = append(statuses, agy)

	copilot := HookStatus{Agent: "copilot", Label: "Copilot", File: homePath(".copilot", "hooks", "agent-voice-notify.json"), LiveMode: "启停 Hook"}
	copilot.Installed = hookInstalled(copilot.File)
	statuses = append(statuses, copilot)

	omp := HookStatus{Agent: "omp", Label: "OMP", File: homePath(".omp", "agent", "hooks", "post", "agent-voice-notify.ts"), LiveMode: "启停 Hook"}
	omp.Installed = hookInstalled(omp.File)
	statuses = append(statuses, omp)

	if piLocalDirExists() {
		pi := HookStatus{Agent: "pi", Label: "Pi", File: homePath(".pi", "agent", "extensions", "agent-voice-notify.ts"), LiveMode: "启停 Hook"}
		pi.Installed = hookInstalled(pi.File)
		statuses = append(statuses, pi)
	}

	zcode := HookStatus{Agent: "zcode", Label: "ZCode", File: zcodeConfigPath(), LiveMode: "结束 Hook"}
	zcode.Installed = hookInstalled(zcode.File)
	statuses = append(statuses, zcode)

	if runtime.GOOS == "windows" {
		statuses = append(statuses, wslStatuses()...)
	}
	return statuses
}

func removeAgyHook(path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	data := readJSONMap(path)
	delete(data, hookMarker)
	_ = writeJSONMap(path, data)
}

func removeWSLHooks(distro, home string) {
	removeJSONHook(wslPath(distro, home, ".codex/hooks.json"), "Stop")
	removeJSONHook(wslPath(distro, home, ".claude/settings.json"), "UserPromptSubmit")
	removeJSONHook(wslPath(distro, home, ".claude/settings.json"), "Stop")
	removeJSONHook(wslPath(distro, home, ".claude/settings.json"), "SessionEnd")
	removeJSONHook(wslPath(distro, home, ".gemini/settings.json"), "BeforeAgent")
	removeJSONHook(wslPath(distro, home, ".gemini/settings.json"), "AfterAgent")
	removeAgyHook(wslPath(distro, home, ".gemini/config/hooks.json"))
	_ = os.Remove(wslPath(distro, home, ".copilot/hooks/agent-voice-notify.json"))
	_ = os.Remove(wslPath(distro, home, ".omp/agent/hooks/post/agent-voice-notify.ts"))
	_ = os.Remove(wslPath(distro, home, ".pi/agent/extensions/agent-voice-notify.ts"))
	_ = os.Remove(wslPath(distro, home, ".config/opencode/plugins/agent-voice-notify.js"))
	_ = os.Remove(wslPath(distro, home, ".local/bin/avn"))
}

func UninstallHooks() {
	removeJSONHook(homePath(".codex", "hooks.json"), "Stop")
	removeJSONHook(homePath(".claude", "settings.json"), "UserPromptSubmit")
	removeJSONHook(homePath(".claude", "settings.json"), "Stop")
	removeJSONHook(homePath(".claude", "settings.json"), "SessionEnd")
	removeJSONHook(homePath(".gemini", "settings.json"), "BeforeAgent")
	removeJSONHook(homePath(".gemini", "settings.json"), "AfterAgent")
	removeAgyHook(homePath(".gemini", "config", "hooks.json"))
	_ = os.Remove(homePath(".copilot", "hooks", "agent-voice-notify.json"))
	_ = os.Remove(homePath(".omp", "agent", "hooks", "post", "agent-voice-notify.ts"))
	_ = os.Remove(homePath(".pi", "agent", "extensions", "agent-voice-notify.ts"))
	_ = os.Remove(homePath(".config", "opencode", "plugins", "agent-voice-notify.js"))
	removeZCodeHook()
	if runtime.GOOS == "windows" {
		for _, distro := range wslDistros() {
			if home := wslHome(distro); home != "" {
				removeWSLHooks(distro, home)
			}
		}
	}
	invalidateWSLStatus()
}
