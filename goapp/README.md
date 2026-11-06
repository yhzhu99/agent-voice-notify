# Agent Voice Notify — Go / MyGo

Desktop app for local voice notifications when coding agents finish a turn. The settings window is a WebView showing a compact local Metro console; one Go binary per platform, no Node runtime, no terminal window, no cgo.

## What it does

- Runs in the tray / menu bar and keeps a settings window backed by the local web console.
- Receives turn-end events from Magpie Hooks. The app is the notification sink; Magpie owns the per-agent hook files.
- Deduplicates and coalesces events, then asks DeepSeek `deepseek-flash` for a short Chinese summary.
- Speaks the result through Edge TTS, with Windows SAPI / macOS `say` as the offline fallback, to the system default audio output. Bluetooth speakers are routed by the OS; there is no XiaoAI-specific integration.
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

Double-click `avn.exe`. It starts the daemon in-process, opens the WebView console, and stays in the tray. Closing the window hides it; quitting the terminal that launched it has no effect because the app is a GUI-subsystem binary. The console is also at `http://127.0.0.1:38472/`.

Autostart is registered through MyGo's login item (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run` on Windows). The tray menu can turn it off.

## Hooks / Magpie

Magpie owns hook installation. Add a Hook in Magpie:

- **何时运行**: 一轮结束时
- **命令**: `"C:\Users\yhzhu\Documents\GitHubProjects\agent-voice-notify\goapp\avn.exe" hook --agent auto --url http://127.0.0.1:38472`
- **Agent**: Codex and Claude Code on Windows are supported today. Magpie cannot yet write WSL, Zed, DeepSeek Harness, omp or ZCode hooks.

Codex requires one `/hooks` approval after Magpie writes the hook. The app's CLI reads the hook JSON from stdin, resolves the agent from the payload, and posts to `/api/event`.

`avn.exe uninstall` removes every hook this app installed, including the WSL wrapper. It does not remove Magpie's own hook entries.

## macOS

Cross-compiled unsigned builds are produced with:

```powershell
.\scripts\build-go.ps1 -Mac
```

`dist/Agent-Voice-Notify-macos-arm64-unsigned.tar.gz` and the amd64 archive contain a minimal `.app` bundle. They are not signed or notarized; macOS Gatekeeper may require right-click → Open, or clearing the quarantine attribute. A real Mac is required to verify the menu bar, TTS and packaging; that verification has not been done here.

## Layout

- `main.go` — MyGo app, WebView, tray, hook CLI
- `web/index.html` — embedded Metro console
- `daemon.go` — HTTP API
- `normalize.go` — hook payload normalisation and transcript reading
- `announcer.go` / `policy.go` — dedupe, coalesce, wording
- `summary.go` — DeepSeek summaries
- `tts.go` — Edge TTS, SAPI/`say` fallback, MyGo audio
- `hooks.go` — idempotent hook installation
- `internal/edge` — vendored Edge TTS client with the Sec-MS-GEC v2 token
