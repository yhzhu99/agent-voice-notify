# Agent Voice Notify

Lightweight pure-Go desktop utility built with [MyGo](https://github.com/egoist/mygo): when a coding agent finishes a turn, it announces the agent and a short Simplified Chinese summary through the system default audio output. One Go binary per platform; no Node runtime, no embedded WebView overhead, no terminal window, no cgo.

Bluetooth speakers (including Xiaomi speakers) work as ordinary system default audio outputs, with no vendor-specific integration required.

## Highlights

- **Menu Bar / Tray Native Popover**: Left-click the menu bar icon (macOS `NSPopover`, Windows floating flyout) for instant access without opening the full settings window; right-click for a minimal quick menu.
  - **Quick Controls**: Master voice toggle switch, volume slider with one-click mute, summary mode segmented switch (LLM / local), 30-minute pause / instant resume, voice preview, and open-at-login toggle.
  - **Live Running Agents**: Real-time list of active coding agents (agent label, project name, live elapsed timer, breathing indicator, manual dismiss) with automatic stale expiration so abruptly exited processes never linger.
  - **Recently Finished Preview**: Compact cards for the latest completed turns with project chip, relative timestamps, concise summary, and one-click voice replay.
- **Native Desktop Settings Console**: Pure-Go MyGo v0.7.4 UI (lazy-created and released on close for minimal idle memory) with toggle switches, segmented controls, sliders, speech rate (0.5x–2.0x), quiet hours, event state filters, custom OpenAI-compatible summary endpoint, Hooks inspection, and full announcement history. The local HTTP console also remains available at `http://127.0.0.1:38472/`.

## Run

- **macOS**: Run `./scripts/build-mac.sh` (or `./scripts/build-mac.sh darwin/arm64`) to build `Agent Voice Notify.app` and `.dmg` under `goapp/dist/`. Drag `Agent Voice Notify.app` into `/Applications` before launching it for the first time so installed hook commands point to `/Applications/Agent Voice Notify.app`.
- **Windows**: Build with `.\scripts\build-go.ps1` and launch `goapp\avn.exe`. It is a Windows GUI-subsystem binary (`-H windowsgui`), lives in the notification tray, and registers itself for login startup.

## Build

Requires Go 1.27.3+.

```bash
./scripts/build-mac.sh                # macOS universal .app + .dmg
./scripts/build-mac.sh darwin/arm64   # Apple Silicon .app + .dmg
```

```powershell
.\scripts\build-go.ps1          # Windows GUI binary
.\scripts\build-go.ps1 -Mac     # also cross-compile macOS arm64/amd64 binaries
```

Architecture and layout details: [`goapp/README.md`](goapp/README.md).

## Update (Windows)

```powershell
.\scripts\update.ps1
```

Stops `avn.exe`, rebuilds, and relaunches it while preserving autostart and hook paths.

## Hooks & Live Activity Tracking

The app owns its hooks idempotently (unchanged files are never rewritten) and repairs missing entries on startup. Run `avn install` to force a repair and print statuses, or `avn uninstall` to remove app-installed hooks while preserving all unrelated user hooks.

| Agent | Local Config | Live Status Mechanism |
| :--- | :--- | :--- |
| **Antigravity (`agy`)** | `~/.gemini/config/hooks.json` (`"agent-voice-notify"` key) | `PreInvocation` (start + step heartbeat) & `Stop` |
| **Claude Code** | `~/.claude/settings.json` | `UserPromptSubmit`, `Stop`, `SessionEnd` |
| **Codex** | `~/.codex/hooks.json` & `~/.codex/config.toml` | `Stop` / `notify` + read-only rollout probe (`~/.codex/sessions`) |
| **Gemini CLI** | `~/.gemini/settings.json` | `BeforeAgent` & `AfterAgent` |
| **Copilot CLI** | `~/.copilot/hooks/agent-voice-notify.json` | `userPromptSubmitted` & `agentStop` |
| **OMP** | `~/.omp/agent/hooks/post/agent-voice-notify.ts` | `agent_start`, `turn_start`, `agent_end`, `session_stop` |
| **Pi** | `~/.pi/agent/extensions/agent-voice-notify.ts` (when `~/.pi/agent` exists) | `agent_start`, `turn_start`, `agent_end`, `agent_settled` |
| **OpenCode (WSL)** | `~/.config/opencode/plugins/agent-voice-notify.js` | `session.status` (`busy`) & `session.idle` |
| **ZCode** | `~/.zcode/cli/config.json` | `Stop` |

- **Windows + WSL**: Installs `~/.local/bin/avn` and agent hooks across every non-Docker WSL distro.
- **Codex Safety**: `hooks.json` keeps only the existing `Stop` handler (preserving `/hooks` trust), and `config.toml` preserves multiline Codex Computer Use `notify` entries by chaining via `--previous-notify`. Codex desktop ephemeral thread-title / session-rename helper turns are filtered out automatically.
- **Interrupted Turns**: Aborted, interrupted, and canceled turns stay silent and immediately clear the running indicator.

## Summary & TTS

- OpenAI-compatible Chat Completions summarization (default DeepSeek `deepseek-flash`, ≤90 Simplified Chinese characters) or instant local first-sentence extraction.
- Configuration and API keys are stored locally in `~/.agent-voice-notify/config.json` (`%USERPROFILE%\.agent-voice-notify\config.json` on Windows).
- Edge TTS is primary; Windows SAPI or macOS `say` is the offline fallback. Audio playback uses MyGo's pure-Go audio package.

## License

Released under the [MIT License](LICENSE).
