# Agent Voice Notify

Go/MyGo desktop app with an embedded WebView console: when a coding agent finishes a turn, it speaks the agent, project and a short Chinese summary through the default audio device. One Go binary per platform; no Node runtime, no terminal window, no cgo.

## Run

- **Windows**: build once, then double-click `goapp\avn.exe`. It is a Windows GUI-subsystem binary, so there is no console window and closing any terminal does not stop it. It lives in the tray and registers itself for login startup.
- **macOS**: unsigned builds are in `goapp\dist\Agent-Voice-Notify-macos-*-unsigned.tar.gz`. They are not signed or notarized; allow them in System Settings or right-click → Open.

The window shows a compact Metro-style console served locally by the daemon: notification on/off, volume, speech rate (1.0x–2.0x, default 1.5x), verbosity, trigger, DeepSeek summary settings (API key visible), per-agent hook status, and recent announcements. The same page is available at `http://127.0.0.1:38472/`.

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

It stops `avn.exe` (the build cannot overwrite a running exe), rebuilds, and starts it again. The autostart entry and hook command path do not change, so no reinstall is needed. If hook files were removed, use the app's **安装 / 修复 Hooks** button and approve `/hooks` in Codex once.

## Hooks

The installer writes all detected Windows hooks (Codex, Claude, Gemini, Copilot, OMP) and, for each WSL distro, a `~/.local/bin/avn` wrapper plus per-agent hooks for Codex, Claude, Gemini, Copilot, OMP, Antigravity, Pi and OpenCode. Codex invalidates hook trust after `hooks.json` changes: open Codex, run `/hooks`, approve the entries, then restart. The app's Hooks tile shows this warning until approval. WSL Codex needs the same approval once inside WSL.

## Summary and TTS

- DeepSeek `deepseek-flash` generates a ≤36-character summary. The prompt explicitly requires Simplified Chinese even when the work log is English.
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
