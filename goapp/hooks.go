package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
)

const hookMarker = "agent-voice-notify"

func homePath(parts ...string) string {
	home, _ := os.UserHomeDir()
	all := append([]string{home}, parts...)
	return filepath.Join(all...)
}

func hiddenCommand(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	return cmd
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
	blob := string(data)
	return strings.Contains(blob, "--marker agent-voice-notify") || strings.Contains(blob, "avn.mjs") || strings.Contains(blob, ".local/bin/avn")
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

func removeAgyHook(path string) {
	if _, err := os.Stat(path); err != nil {
		return
	}
	data := readJSONMap(path)
	delete(data, hookMarker)
	_ = writeJSONMap(path, data)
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

func wslHome(distro string) string {
	out, err := hiddenCommand("wsl.exe", "-d", distro, "-e", "sh", "-lc", `printf %s "$HOME"`).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func wslPath(distro, home, rel string) string {
	return `\\wsl.localhost\` + distro + strings.ReplaceAll(path.Join(home, rel), "/", `\`)
}

func removeWSLHooks(distro, home string) {
	removeJSONHook(wslPath(distro, home, ".codex/hooks.json"), "Stop")
	removeJSONHook(wslPath(distro, home, ".claude/settings.json"), "Stop")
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
	removeJSONHook(homePath(".claude", "settings.json"), "Stop")
	removeJSONHook(homePath(".gemini", "settings.json"), "AfterAgent")
	removeAgyHook(homePath(".gemini", "config", "hooks.json"))
	_ = os.Remove(homePath(".copilot", "hooks", "agent-voice-notify.json"))
	_ = os.Remove(homePath(".omp", "agent", "hooks", "post", "agent-voice-notify.ts"))
	_ = os.Remove(homePath(".pi", "agent", "extensions", "agent-voice-notify.ts"))
	_ = os.Remove(homePath(".config", "opencode", "plugins", "agent-voice-notify.js"))

	if runtime.GOOS == "windows" {
		for _, distro := range wslDistros() {
			home := wslHome(distro)
			if home != "" {
				removeWSLHooks(distro, home)
			}
		}
	}
}
