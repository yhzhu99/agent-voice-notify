# Agent Voice Notify — Go / MyGo

Native desktop app for local voice notifications and live coding-agent status tracking. Built in pure Go with MyGo v0.7.4 (Menu Bar `NSPopover` + native settings window, no Node runtime, no WebView process, no cgo).

## Architecture

- **Menu Bar / Tray Popover** (`ui_popover.go`): Left-click opens a native macOS `NSPopover` (Windows floating flyout) with master switch, volume/mute slider, LLM/local summary toggle, 30-min pause/resume, preview, open-at-login toggle, live running agents, and recently finished summaries with one-click replay. Right-click opens a minimal native menu.
- **Native Settings Window** (`ui_mainwindow.go`): Lazy-created on demand and released on close to keep background RSS minimal and idle CPU at 0%. Covers Notifications & Voice, Summary & Policy, Hooks Integration, and Live Activity & History.
- **Live Activity Tracker** (`activity.go`): Combines explicit lifecycle start/heartbeat/end hooks with a cached, read-only Codex rollout probe and per-agent stale TTLs.
- **Local HTTP Daemon** (`daemon.go`): Listens on `127.0.0.1:38472` for hook callbacks (`/api/event`), status (`/api/status`), config patches (`/api/config`), replay (`/api/replay`), dismiss (`/api/running/dismiss`), and an optional embedded browser view (`/`).
- **Audio & Summary** (`announcer.go`, `summary.go`, `tts.go`): Deduplicates and coalesces turn-end events, generates a concise Simplified Chinese summary via DeepSeek/OpenAI-compatible API or local extraction, and speaks via Edge TTS with Windows SAPI / macOS `say` offline fallback.
- **Data Storage**: Config and announcement history live under `~/.agent-voice-notify/`.

## Build

Requires Go 1.27.3 or newer.

### macOS

```bash
./scripts/build-mac.sh                 # darwin/universal (.app + .dmg)
./scripts/build-mac.sh darwin/arm64    # Apple Silicon only
```

Outputs are written under `goapp/dist/<platform>/`:
- `Agent Voice Notify.app` (ad-hoc signed with `AppIcon.icns`, `Info.plist`, `LSUIElement: true`)
- `agent-voice-notify-0.1.0*.dmg`

Move `Agent Voice Notify.app` to `/Applications` before launching so hook commands resolve to `/Applications/Agent Voice Notify.app`.

### Windows

```powershell
cd goapp
go build -ldflags "-H windowsgui" -o avn.exe .
```

`-H windowsgui` removes the console window and detaches the app from any terminal. The Windows icon and DPI manifest come from `rsrc_windows_amd64.syso`. You can also use `..\scripts\build-go.ps1` / `..\scripts\build-go.ps1 -Mac`.

## CLI Subcommands

```bash
avn status      # Print live daemon JSON status (config, queue, TTS, running agents, hooks)
avn install     # Idempotently install or repair supported hooks
avn uninstall   # Remove app-installed hooks while keeping unrelated user hooks
avn test        # Trigger a test voice notification via the running daemon
avn hook ...    # Internal hook entrypoint invoked by coding agents
```

## Layout

- `main.go` — MyGo app lifecycle, tray, `NSPopover`, lazy main window, hook CLI
- `ui_theme.go` — Apple/Swiss palette, embedded SVG icons, Retina menu bar template icon, formatters
- `ui_components.go` — Apple toggle switch, segmented control, breathing status dot, volume/mute control, replay button
- `ui_popover.go` — Menu Bar `NSPopover` / tray flyout view
- `ui_mainwindow.go` — Native 4-tab desktop settings and live activity console
- `activity.go` — Real-time running agent tracker, stale TTL pruning, cached Codex rollout probe
- `daemon.go` — Local HTTP API (`127.0.0.1:38472`)
- `normalize.go` — Hook payload normalization, interruption filtering, transcript parsing
- `announcer.go` / `policy.go` — Deduplication, coalescing, quiet hours, trigger policy
- `summary.go` — OpenAI-compatible / DeepSeek summary client
- `tts.go` — Edge TTS, SAPI/`say` fallback, MyGo audio playback
- `hooks.go` — Idempotent hook installers and status checks
- `web/index.html` — Optional embedded browser console
- `mygo.json` — MyGo bundle metadata and macOS `.app` / `.dmg` config
- `internal/edge` — Vendored Edge TTS client with Sec-MS-GEC v2 token

## License

MIT — see [`../LICENSE`](../LICENSE).
