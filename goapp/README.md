# Agent Voice Notify — Go / MyGo

Desktop app for local voice notifications when coding agents finish a turn. The settings window is a WebView showing a sidebar-tabbed local console; one Go binary per platform, no Node runtime, no terminal window, no cgo.

## What it does

- Runs in the tray / menu bar and keeps a settings window backed by the local web console.
- Receives turn-end events from the app-owned Codex, Claude, Gemini, Antigravity, Copilot, OMP, ZCode and WSL hooks.
- Deduplicates and coalesces events, then asks DeepSeek `deepseek-flash` for a short Chinese summary. The spoken text is Agent + result; project paths are not read aloud.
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

Autostart is registered through MyGo's login item (`HKCU\Software\Microsoft\Windows\CurrentVersion\Run` on Windows, `SMAppService` login item on macOS when run from `.app`). The tray menu can turn it off.

## Hooks

The app owns and repairs its hooks. On startup it checks all supported hooks and installs any that are missing; `avn.exe install` forces a repair.

- Windows: Codex, Claude, Gemini, Antigravity, Copilot, OMP, ZCode
- Every WSL distro: `~/.local/bin/avn` wrapper plus Codex, Claude, Gemini, Copilot, OMP, Antigravity, Pi and OpenCode. Multiple distros are grouped separately; a single distro hides the redundant distro line.
- Antigravity: a `Stop` hook under the `"agent-voice-notify"` key in `~/.gemini/config/hooks.json` with `--agent agy --event Stop`, preserving other named hooks.
- ZCode desktop: a Stop hook in `~/.zcode/cli/config.json` with `--agent zcode`. The Claude hook in `~/.claude/settings.json` is shown by ZCode under 旧版; leave it for Claude and do not import it.
- `macOS`: local Codex, Claude, Gemini, Antigravity, Copilot, OMP and ZCode hooks only; no WSL group, and the Hooks tab is labeled macOS.

Codex requires one `/hooks` approval after the hook file changes. There is no Magpie Hook in the loop. `avn.exe uninstall` removes the app-installed hooks.

Codex desktop uses the legacy `notify` array in `~/.codex/config.toml`; the installer points it at `avn hook --agent codex ...`, accepts the notify payload as JSON on stdin or as a positional argument, and ignores ephemeral thread-title / session-rename helper turns. Restart Codex desktop after changing it.

## macOS

On macOS, build a universal `.app` bundle and `.dmg` disk image via MyGo (`goapp/mygo.json`):

```bash
./scripts/build-mac.sh                 # darwin/universal (.app + .dmg)
./scripts/build-mac.sh darwin/arm64    # Apple Silicon only
```

Output is written to `goapp/dist/darwin-universal/`:
- `Agent Voice Notify.app` (ad-hoc signed locally with `AppIcon.icns` and `Info.plist`)
- `agent-voice-notify-0.1.0.dmg` (drag-to-Applications disk image)

Drag `Agent Voice Notify.app` into `/Applications` before opening it for the first time so installed hook commands point to `/Applications/Agent Voice Notify.app`.

From Windows, raw cross-compiled binaries can still be produced with `.\scripts\build-go.ps1 -Mac`.

## Layout

- `main.go` — MyGo app, WebView, tray, hook CLI
- `mygo.json` — MyGo bundle metadata and macOS `.app` / `.dmg` config
- `web/index.html` — embedded sidebar-tabbed console
- `daemon.go` — HTTP API
- `normalize.go` — hook payload normalisation and transcript reading
- `announcer.go` / `policy.go` — dedupe, coalesce, wording
- `summary.go` — DeepSeek summaries
- `tts.go` — Edge TTS, SAPI/`say` fallback, MyGo audio
- `hooks.go` — idempotent hook installation
- `internal/edge` — vendored Edge TTS client with the Sec-MS-GEC v2 token
