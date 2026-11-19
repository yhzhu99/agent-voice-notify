# Agent Voice Notify

Go/MyGo desktop app with an embedded WebView console: when a coding agent finishes a turn, it speaks the agent and a short Chinese summary through the system default audio output. Bluetooth speakers, including a Xiaomi speaker, are ordinary default outputs: Windows routes audio there when connected, with no XiaoAI-specific integration. One Go binary per platform; no Node runtime, no terminal window, no cgo.

## Run

- **Windows**: build once, then double-click `goapp\avn.exe`. It is a Windows GUI-subsystem binary, so there is no console window and closing any terminal does not stop it. It lives in the tray and registers itself for login startup.
- **macOS**: run `./scripts/build-mac.sh` to build the universal `.app` bundle and `.dmg` disk image under `goapp/dist/darwin-universal/` (`Agent Voice Notify.app` and `agent-voice-notify-0.1.0.dmg`, ad-hoc signed locally). Drag `Agent Voice Notify.app` into `/Applications` before launching it for the first time so installed hook commands point to `/Applications/Agent Voice Notify.app`.

The window shows a sidebar-tabbed console served locally by the daemon: notification & voice controls (on/off, pause, volume, speech rate 0.5x–2.0x, preview), announcement & DeepSeek summary settings (verbosity, trigger, API key with show/hide toggle), agent Hooks status, and recent announcements. The same page is available at `http://127.0.0.1:38472/`.

## Build

Requires Go 1.27.3+.

```powershell
.\scripts\build-go.ps1          # Windows GUI binary
.\scripts\build-go.ps1 -Mac     # also cross-compile macOS arm64/amd64
```

```bash
./scripts/build-mac.sh          # macOS universal .app + .dmg (or pass darwin/arm64)
```

Details: [`goapp/README.md`](goapp/README.md).

## Update

```powershell
.\scripts\update.ps1
```

It stops `avn.exe` (the build cannot overwrite a running exe), rebuilds, and starts it again. The autostart entry and the app hook command path do not change.

## Hooks

The app owns the hooks; Magpie is not used. On startup it checks every supported hook and runs a repair install if any is missing. `goapp\avn.exe install` forces the repair and prints all statuses.

- Windows: Codex, Claude, Gemini, Antigravity, Copilot, OMP, ZCode
- Every WSL distro: `~/.local/bin/avn` wrapper plus Codex, Claude, Gemini, Copilot, OMP, Antigravity, Pi and OpenCode. With more than one distro the Hooks tab groups by distro; with one the distro line is omitted.
- Antigravity: a `Stop` hook under the `"agent-voice-notify"` key in `~/.gemini/config/hooks.json` (`--agent agy --event Stop`), preserving any other named hooks in that file.
- ZCode desktop: a `Stop` hook in `~/.zcode/cli/config.json` with `--agent zcode`. ZCode may also list the Claude hook from `~/.claude/settings.json` under 旧版; that one belongs to Claude Code. Do not import it, or ZCode will run a second, Claude-labelled hook.
- macOS: Codex, Claude, Gemini, Antigravity, Copilot, OMP and ZCode at the local home directory. There is no WSL group on macOS; the Hooks tab is labeled `macOS`.

Codex invalidates hook trust after `hooks.json` changes: open Codex, run `/hooks`, approve the entries, then restart. The app is the single hook owner, so there is no second Magpie Hook to keep in sync. `goapp\avn.exe uninstall` removes the app-installed hooks.

Codex desktop currently runs the legacy `notify` entry in `~/.codex/config.toml`, not the new `.codex/hooks.json` Stop hook. The installer points `notify` at `avn.exe hook --agent codex ...` (or the `.app` executable on macOS) and automatically ignores ephemeral thread-title / session-rename helper turns; fully restart Codex desktop after changing it.

Interrupted, aborted, and canceled turns are silent, regardless of the notification trigger or verbosity. The app checks lifecycle metadata and the matching turn in the transcript, so an interruption cannot announce an older assistant reply as completed. For Codex legacy notifications that omit the transcript path, it finds the rollout by thread ID under `$CODEX_HOME/sessions` (default `~/.codex/sessions`; WSL uses that distro's home). If neither cancellation metadata nor a readable transcript is available, the app cannot infer cancellation from reply text alone.

Codex desktop's background task-title and retrieval-description generation is also silent: replies consisting of a JSON object with a nonempty string `title` and optional string `description` are ignored before summarization or speech. Ordinary prose about titles/summaries, JSON results with additional fields, and other agents' replies are unaffected.

## Summary and TTS

- DeepSeek `deepseek-flash` generates a ≤90-character summary. The prompt explicitly requires Simplified Chinese even when the work log is English.
- The API key is stored locally in `~/.agent-voice-notify/config.json` (`%USERPROFILE%\.agent-voice-notify\config.json` on Windows) and can be viewed or hidden in the settings window.
- Edge TTS is primary; Windows SAPI or macOS `say` is the offline fallback. Audio plays through MyGo's pure-Go audio package.

## WSL and magpie-image

If WSL Codex reports a `magpie-image` configuration error, do not use the Windows stdio executable there. Use the HTTP MCP endpoint:

```toml
[mcp_servers.magpie-image]
url = "http://127.0.0.1:3425/mcp/run/magpie-image"
tool_timeout_sec = 660
```

WSL mirrored networking reaches the Windows magpie gateway. The image provider is magpie's `medx` provider; the key is the one configured in magpie.
