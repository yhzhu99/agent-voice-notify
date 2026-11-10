# Agent Voice Notify

Go/MyGo desktop app with an embedded WebView console: when a coding agent finishes a turn, it speaks the agent and a short Chinese summary through the system default audio output. Bluetooth speakers, including a Xiaomi speaker, are ordinary default outputs: Windows routes audio there when connected, with no XiaoAI-specific integration. One Go binary per platform; no Node runtime, no terminal window, no cgo.

## Run

- **Windows**: build once, then double-click `goapp\avn.exe`. It is a Windows GUI-subsystem binary, so there is no console window and closing any terminal does not stop it. It lives in the tray and registers itself for login startup.
- **macOS**: unsigned builds are in `goapp\dist\Agent-Voice-Notify-macos-*-unsigned.tar.gz`. They are not signed or notarized; allow them in System Settings or right-click → Open.

The window shows a compact Metro-style console served locally by the daemon: notification on/off, volume, speech rate (1.0x–2.0x, default 1.5x), verbosity, trigger, DeepSeek summary settings (API key visible), and recent announcements. The same page is available at `http://127.0.0.1:38472/`.

## Build

Requires Go 1.27.3+.

```powershell
.\scripts\build-go.ps1          # Windows GUI binary
.\scripts\build-go.ps1 -Mac     # also cross-compile macOS arm64/amd64
```

Details: [`goapp/README.md`](goapp/README.md).

## Update

```powershell
.\scripts\update.ps1
```

It stops `avn.exe` (the build cannot overwrite a running exe), rebuilds, and starts it again. The autostart entry and the app hook command path do not change.

## Hooks

The app owns the hooks; Magpie is not used. On startup it checks every supported hook and runs a repair install if any is missing. `goapp\avn.exe install` forces the repair and prints all statuses.

- Windows: Codex, Claude, Gemini, Copilot, OMP, ZCode
- Every WSL distro: `~/.local/bin/avn` wrapper plus Codex, Claude, Gemini, Copilot, OMP, Antigravity, Pi and OpenCode. With more than one distro the Hooks tile groups by distro; with one the distro line is omitted.
- ZCode desktop: a `Stop` hook in `~/.zcode/cli/config.json` with `--agent zcode`. ZCode may also list the Claude hook from `~/.claude/settings.json` under 旧版; that one belongs to Claude Code. Do not import it, or ZCode will run a second, Claude-labelled hook.
- macOS: Codex, Claude, Gemini, Copilot, OMP and ZCode at the local home directory. There is no WSL group on macOS; the tile says `macOS`.

Codex invalidates hook trust after `hooks.json` changes: open Codex, run `/hooks`, approve the entries, then restart. The app is the single hook owner, so there is no second Magpie Hook to keep in sync. `goapp\avn.exe uninstall` removes the app-installed hooks.

Codex desktop currently runs the legacy `notify` entry in `~/.codex/config.toml`, not the new `.codex/hooks.json` Stop hook. The installer points `notify` at `avn.exe hook --agent codex ...`; fully restart Codex desktop after changing it.

Interrupted, aborted, and canceled turns are silent, regardless of the notification trigger or verbosity. The app checks lifecycle metadata and the matching turn in the transcript, so an interruption cannot announce an older assistant reply as completed. For Codex legacy notifications that omit the transcript path, it finds the rollout by thread ID under `$CODEX_HOME/sessions` (default `~/.codex/sessions`; WSL uses that distro's home). If neither cancellation metadata nor a readable transcript is available, the app cannot infer cancellation from reply text alone.

Codex desktop's background task-title and retrieval-description generation is also silent: replies consisting of a JSON object with a nonempty string `title` and optional string `description` are ignored before summarization or speech. Ordinary prose about titles/summaries, JSON results with additional fields, and other agents' replies are unaffected.

## Summary and TTS

- DeepSeek `deepseek-flash` generates a ≤90-character summary. The prompt explicitly requires Simplified Chinese even when the work log is English.
- The API key is stored locally in `%USERPROFILE%\.agent-voice-notify\config.json` and is shown in the settings window.
- Edge TTS is primary; Windows SAPI or macOS `say` is the offline fallback. Audio plays through MyGo's pure-Go audio package.

## WSL and magpie-image

If WSL Codex reports a `magpie-image` configuration error, do not use the Windows stdio executable there. Use the HTTP MCP endpoint:

```toml
[mcp_servers.magpie-image]
url = "http://127.0.0.1:3425/mcp/run/magpie-image"
tool_timeout_sec = 660
```

WSL mirrored networking reaches the Windows magpie gateway. The image provider is magpie's `medx` provider; the key is the one configured in magpie.
