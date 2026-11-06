# Agent Voice Notify — Go / MyGo

Native desktop app for local voice notifications when coding agents finish a turn. One Go binary per platform, no Node runtime, no terminal window, no cgo.

## What it does

- Runs in the tray / menu bar and keeps a native settings window.
- Receives turn-end events from Codex, Gemini, Copilot, OMP and the WSL wrapper.
- Deduplicates and coalesces events, then asks DeepSeek `deepseek-flash` for a short Chinese summary.
- Speaks the result through Edge TTS, with Windows SAPI / macOS `say` as the offline fallback.
- Plays audio through MyGo's pure-Go audio package; no `ffplay` or external player.
- Stores config and history under `~/.agent-voice-notify/`.

## Build

Requires Go 1.27.3 or newer.

```powershell
cd goapp
go build -ldflags "-H windowsgui" -o avn.exe .
```

`-H windowsgui` is required: it is what removes the black console window and detaches the app from any terminal.

The Windows icon and DPI manifest come from `rsrc_windows_amd64.syso`, generated with:

```powershell
go run github.com/tc-hib/go-winres@latest simply `
  --icon ..\assets\agent-voice-notify.ico `
  --manifest gui `
  --product-name "Agent Voice Notify" `
  --file-version 0.1.0 --product-version 0.1.0
```

Or run `..\scripts\build-go.ps1` / `..\scripts\build-go.ps1 -Mac`.

## Run

Double-click `avn.exe`. It starts the daemon in-process, opens the native window, and stays in the tray. Closing the window hides it; quitting the terminal that launched it has no effect because the app is a GUI-subsystem binary.

Autostart is registered through MyGo's login item (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run` on Windows). The tray menu can turn it off.

## Hooks

`avn.exe install` writes:

- Codex `~/.codex/hooks.json` (`Stop`)
- Gemini `~/.gemini/settings.json` (`AfterAgent`)
- Copilot `~/.copilot/hooks/agent-voice-notify.json` (`agentStop`)
- OMP `~/.omp/agent/hooks/post/agent-voice-notify.ts` (`session_stop`)
- WSL `~/.local/bin/avn` wrapper, so existing WSL hooks call the Go binary

Codex still needs a one-time `/hooks` approval after the hook file changes.

OpenCode, Pi and Antigravity WSL extensions from the previous installer keep posting to the same local HTTP endpoint; they do not depend on Node.

## macOS

Cross-compiled unsigned builds are produced with:

```powershell
.\scripts\build-go.ps1 -Mac
```

`dist/Agent-Voice-Notify-macos-arm64-unsigned.tar.gz` and the amd64 archive contain a minimal `.app` bundle. They are not signed or notarized; macOS Gatekeeper may require right-click → Open, or clearing the quarantine attribute. A real Mac is required to verify the menu bar, TTS and packaging; that verification has not been done here.

## Layout

- `main.go` — MyGo app, native UI, tray, hook CLI
- `daemon.go` — HTTP API
- `normalize.go` — hook payload normalisation and transcript reading
- `announcer.go` / `policy.go` — dedupe, coalesce, wording
- `summary.go` — DeepSeek summaries
- `tts.go` — Edge TTS, SAPI/`say` fallback, MyGo audio
- `hooks.go` — idempotent hook installation
- `internal/edge` — vendored Edge TTS client with the Sec-MS-GEC v2 token

The Node implementation in the repository root is the legacy version and will be removed after Go parity is verified.
