package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

type HookStatus struct {
	Agent     string `json:"agent"`
	Label     string `json:"label"`
	File      string `json:"file"`
	Installed bool   `json:"installed"`
	Note      string `json:"note"`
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
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func containsMarker(value any) bool {
	data, _ := json.Marshal(value)
	return strings.Contains(string(data), hookMarker)
}

func installJSONHook(path, event, agent string, timeout int, name string) error {
	data := readJSONMap(path)
	hooks, _ := data["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
	}
	groups, _ := hooks[event].([]any)
	var kept []any
	for _, group := range groups {
		if !containsMarker(group) {
			kept = append(kept, group)
		}
	}
	handler := map[string]any{
		"type":    "command",
		"command": hookCommand(agent),
		"timeout": timeout,
	}
	if name != "" {
		handler["name"] = name
	}
	kept = append(kept, map[string]any{"hooks": []any{handler}})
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
	return err == nil && strings.Contains(string(data), hookMarker)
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

func installWSLWrapper() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	wsl := exec.Command("wsl.exe", "-l", "-q")
	if err := wsl.Run(); err != nil {
		return false
	}
	exe := wslExePath()
	if strings.Contains(exe, "'") {
		return false
	}
	script := fmt.Sprintf(`mkdir -p "$HOME/.local/bin"
cat > "$HOME/.local/bin/avn" <<'WRAP'
#!/bin/sh
exec "%s" "$@" --distro "${WSL_DISTRO_NAME:-}" --cwd "$PWD"
WRAP
chmod +x "$HOME/.local/bin/avn"
`, exe)
	out, err := exec.Command("wsl.exe", "-e", "bash", "-lc", script).CombinedOutput()
	if err != nil {
		_ = out
		return false
	}
	return true
}

func wslStatus() HookStatus {
	if runtime.GOOS != "windows" {
		return HookStatus{}
	}
	out, err := exec.Command("wsl.exe", "-e", "sh", "-lc", `test -x "$HOME/.local/bin/avn" && echo yes || echo no`).Output()
	if err != nil {
		return HookStatus{Agent: "wsl", Label: "WSL", Installed: false, Note: "WSL 不可用"}
	}
	return HookStatus{
		Agent:     "wsl",
		Label:     "WSL",
		File:      "~/.local/bin/avn",
		Installed: strings.TrimSpace(string(out)) == "yes",
	}
}


func ompExtension() string {
	return `// agent-voice-notify
const ENDPOINT = "http://127.0.0.1:38472/api/event?agent=omp";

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
`
}

func installOMP() {
	dir := homePath(".omp", "agent")
	if _, err := os.Stat(dir); err != nil {
		return
	}
	path := filepath.Join(dir, "hooks", "post", "agent-voice-notify.ts")
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte(ompExtension()), 0o644)
}

func InstallHooks() []HookStatus {
	_ = installJSONHook(homePath(".codex", "hooks.json"), "Stop", "codex", 10, "")
	if _, err := os.Stat(homePath(".claude")); err == nil {
		_ = installJSONHook(homePath(".claude", "settings.json"), "Stop", "claude", 10, "")
	}
	if _, err := os.Stat(homePath(".gemini")); err == nil {
		_ = installJSONHook(homePath(".gemini", "settings.json"), "AfterAgent", "gemini", 5000, hookMarker)
	}
	if _, err := os.Stat(homePath(".copilot")); err == nil {
		command := hookCommand("copilot")
		handler := map[string]any{"type": "command", "command": command, "timeoutSec": 5}
		if runtime.GOOS == "windows" {
			handler = map[string]any{
				"type":       "command",
				"powershell": fmt.Sprintf("& '%s' 'hook' '--agent' 'copilot' '--url' 'http://127.0.0.1:38472' '--marker' '%s'", strings.ReplaceAll(executablePath(), "'", "''"), hookMarker),
				"timeoutSec": 5,
			}
		}
		data := map[string]any{"version": 1, "hooks": map[string]any{"agentStop": []any{handler}}}
		_ = writeJSONMap(homePath(".copilot", "hooks", "agent-voice-notify.json"), data)
	}
	installOMP()
	installWSLWrapper()
	return HookStatuses()
}

func HookStatuses() []HookStatus {
	var statuses []HookStatus
	codex := HookStatus{Agent: "codex", Label: "Codex", File: homePath(".codex", "hooks.json")}
	codex.Installed = hookInstalled(codex.File)
	if codex.Installed {
		codex.Note = codexNote()
	}
	statuses = append(statuses, codex)

	claude := HookStatus{Agent: "claude", Label: "Claude", File: homePath(".claude", "settings.json")}
	if _, err := os.Stat(homePath(".claude")); err == nil {
		claude.Installed = hookInstalled(claude.File)
	}
	statuses = append(statuses, claude)

	gemini := HookStatus{Agent: "gemini", Label: "Gemini", File: homePath(".gemini", "settings.json")}
	if _, err := os.Stat(homePath(".gemini")); err == nil {
		gemini.Installed = hookInstalled(gemini.File)
	}
	statuses = append(statuses, gemini)

	copilot := HookStatus{Agent: "copilot", Label: "Copilot", File: homePath(".copilot", "hooks", "agent-voice-notify.json")}
	if _, err := os.Stat(homePath(".copilot")); err == nil {
		copilot.Installed = hookInstalled(copilot.File)
	}
	statuses = append(statuses, copilot)

	omp := HookStatus{Agent: "omp", Label: "OMP", File: homePath(".omp", "agent", "hooks", "post", "agent-voice-notify.ts")}
	if _, err := os.Stat(homePath(".omp", "agent")); err == nil {
		omp.Installed = hookInstalled(omp.File)
	}
	statuses = append(statuses, omp)

	if runtime.GOOS == "windows" {
		statuses = append(statuses, wslStatus())
	}
	return statuses
}

func UninstallHooks() {
	removeJSONHook(homePath(".codex", "hooks.json"), "Stop")
	removeJSONHook(homePath(".claude", "settings.json"), "Stop")
	removeJSONHook(homePath(".gemini", "settings.json"), "AfterAgent")
	_ = os.Remove(homePath(".copilot", "hooks", "agent-voice-notify.json"))
	if runtime.GOOS == "windows" {
		_ = exec.Command("wsl.exe", "-e", "bash", "-lc", `rm -f "$HOME/.local/bin/avn"`).Run()
	}
}
