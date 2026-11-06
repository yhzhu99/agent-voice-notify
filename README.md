# Agent Voice Notify

本地常驻的语音通知服务：任何 coding agent 完成一轮任务时，把 **agent、项目、一句话摘要** 读出来。声音走当前 Windows 默认音频设备，蓝牙连哪个就从哪个出，不依赖小米云或小爱账号。

## 它是怎么工作的

```mermaid
flowchart LR
  A[Codex / Claude / Gemini / Copilot<br/>OMP / OpenCode] -->|turn-end hook| B[avn hook --agent X]
  B -->|POST /api/event| C[127.0.0.1:38472 daemon]
  C --> D[去重 + 合并窗口 + 策略]
  D --> E[摘要: 本地截取]
  E --> F[语音队列]
  F --> G[Edge TTS]
  G -->|失败| H[Windows SAPI]
  G --> I[ffplay → 默认音频设备]
  H --> I
  C --> J[Web 控制台 / SSE / 历史]
  C --> K[MCP: notify / status / pause]
  W[WSL hooks] -->|mirrored localhost| C
```

- **hook** 负责“这一轮结束了”这个事实，比让模型自己调用 MCP 工具可靠。
- **daemon** 负责降噪：同一轮只播一次、3 秒内多个事件合并、子 agent 不播、可设静默时段。
- **Web 控制台** 只放日常调整：开关、音量、语速、详略、触发条件、历史。
- **magpie** 只负责把 `/mcp` 工具下发给所有 agent；它不能写 hooks，所以 hook 由本项目的安装器负责。

## 快速开始

```powershell
cd C:\Users\yhzhu\Documents\GitHubProjects\agent-voice-notify
npm install
node bin\avn.mjs install
node bin\avn.mjs open
```

`install` 会：

1. 自动探测已安装的 agent，写入各自的 turn-end hook（幂等，可重复运行）。
2. 在 WSL 里写一个 `~/.local/bin/avn` 包装器，并给 WSL 里检测到的 agent 装同样的 hook。
3. 编译 `agent-voice-notify.exe` 托盘启动器，写入当前用户的登录启动项，并立即启动。

之后**双击 `agent-voice-notify.exe`** 就会启动后台服务并打开控制台；也可以直接从托盘菜单操作。登录自启走 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`，不再使用计划任务。

## 托盘与启动

`agent-voice-notify.exe` 是一个约 10 KB 的 WinForms 托盘程序，源码在 `launcher/AgentVoiceNotify.cs`，由 `scripts/build-launcher.ps1` 用系统自带的 `csc.exe` 编译。

托盘菜单：

- 打开控制台
- 试听
- 暂停 30 分钟
- 恢复播报
- 停止服务并退出
- 退出托盘（保留后台服务）

它会每 15 秒检查一次 daemon，daemon 崩溃会自动拉起。双击托盘图标或双击 exe 都会打开控制台。

### Codex 需要批准一次

Codex 对 `hooks.json` 的每次修改都会让信任哈希失效。安装后第一次运行 Codex 时，在 `/hooks` 里批准新增的 `agent-voice-notify` 条目即可。Web 控制台的 Hook 状态会显示“需在 Codex /hooks 批准”。

### 试听

```powershell
node bin\avn.mjs speak "语音通知已经就绪。"
```

或者在控制台点“试听”。

## 支持的 agent

| Agent | 机制 | 状态输出 |
|---|---|---|
| Codex | `~/.codex/hooks.json` 的 `Stop` | `last_assistant_message` |
| Claude Code | `~/.claude/settings.json` 的 `Stop` | `last_assistant_message` |
| Gemini CLI | `~/.gemini/settings.json` 的 `AfterAgent` | `prompt_response` |
| GitHub Copilot CLI | `~/.copilot/hooks/agent-voice-notify.json` 的 `agentStop` | 从 `transcriptPath` 尾部提取 |
| OMP | `~/.omp/agent/hooks/post/agent-voice-notify.ts` 的 `session_stop` | `last_assistant_message` |
| OpenCode | `~/.config/opencode/plugins/agent-voice-notify.js` 的 `session.idle` | 调 `session.messages` 取最后一条 assistant |
| Pi（WSL） | `~/.pi/agent/extensions/agent-voice-notify.ts` 的 `agent_settled` | 从 `turn_end` 缓存最后一条回复 |

Windows 与 WSL 都适用；WSL 里没有安装的 agent 会被自动跳过。

长尾 agent（zcode、droid、kimi、dsh、grok、agy、devin、commandcode、zed）还没有内置适配器。它们中的大多数也能通过同样的 `avn hook --agent <id>` 命令接入，欢迎按现有 adapter 的形式补一个。

## 播报内容

| 详略 | 示例 |
|---|---|
| 极简 | `Codex，z1x-app，完成。` |
| 标准 | `Codex，z1x-app，完成。修好了登录跳转。` |
| 详细 | `Codex，z1x-app，完成，用时 2 分 5 秒。修好了登录跳转，并补了回归测试。` |

状态词：

- `completed` → 完成
- `blocked`（最后一句是问句）→ 等你确认
- `error` → 出错

多个任务在合并窗口内结束时合成一句；超过 3 个时播报数量和 agent 名。

## 配置

配置文件：`%USERPROFILE%\.agent-voice-notify\config.json`。日常不需要手改，Web 控制台会写这个文件。

| 字段 | 说明 |
|---|---|
| `enabled` | 总开关 |
| `volume` / `rate` | 0–100 音量；-5–5 语速 |
| `engine` | `auto` / `edge` / `sapi` |
| `voice` | Edge 音色，默认 `zh-CN-XiaoxiaoNeural` |
| `sapiVoice` | 离线回退音色，默认 `Microsoft Huihui Desktop` |
| `verbosity` | `minimal` / `standard` / `detailed` |
| `trigger` | `every_turn` / `long_task` / `completion_only` |
| `minDurationSec` | 长任务阈值 |
| `coalesceMs` | 合并窗口，最小 300 ms |
| `notify` | 完成 / 等待确认 / 出错 分别开关 |
| `quietHours` | 静默时段 |

## TTS 与音频

- **Edge TTS**：默认。`msedge-tts` 直接连接微软 Edge Read Aloud 接口，不需要代理；音质明显好于系统音色。
- **SAPI 回退**：Edge 失败或断网时自动使用 `System.Speech`，完全离线。
- **播放**：`ffplay -nodisp -autoexit -volume N`，始终走当前默认音频设备。蓝牙耳机/音箱连上后 Windows 自动切默认设备即可。
- 音量是 TTS 自身增益，不改系统音量。

## WSL

`install` 默认同时处理 WSL：

- 在 WSL 写 `~/.local/bin/avn`，它通过 interop 调 Windows 的 `node.exe` 和本仓库的 `bin/avn.mjs`。
- 在 WSL 的 `~/.claude`、`~/.codex`、`~/.gemini`、`~/.omp/agent` 里写入同样的 hook。
- 网络走 WSL 的 mirrored localhost，daemon 仍然只有一个，跑在 Windows 上。

不想装 WSL：

```powershell
node bin\avn.mjs install --no-wsl
```

## MCP（可选）

daemon 在 `/mcp` 暴露三个工具：`notify`、`status`、`pause`（另有 `resume`）。用 magpie 下发给所有 agent：

```powershell
magpie library mcp add agent-voice-notify http://127.0.0.1:38472/mcp
```

> magpie 的 library 只能下发 MCP，不能下发 hooks；自动播报仍然依赖上面的 hook 安装器。

## 管理

```powershell
node bin\avn.mjs status
node bin\avn.mjs status --json
node bin\avn.mjs events 20
node bin\avn.mjs pause 60
node bin\avn.mjs resume
node bin\avn.mjs stop
node bin\avn.mjs uninstall
```

`uninstall` 会移除所有 hook、WSL 包装器、托盘启动器和登录启动项，但保留配置与历史。

## 排障

| 现象 | 排查 |
|---|---|
| 控制台打不开 | `node bin\avn.mjs status`；看 `%USERPROFILE%\.agent-voice-notify\log\daemon.log` |
| 有记录但没声音 | 看控制台右上角 TTS 引擎；确认默认音频设备是蓝牙；用“试听”验证 |
| Edge 回退到 SAPI | 检查网络；日志里会有 `edge tts failed, falling back to sapi` |
| Codex 不播 | 运行 `/hooks` 批准 `agent-voice-notify` |
| WSL 不播 | `wsl -e ~/.local/bin/avn status`；确认 mirrored networking 或 interop 可用 |
| 太吵 | 调低触发频率或打开静默时段 |

## 隐私

事件内容和摘要只在本机 daemon 内处理，历史写在 `%USERPROFILE%\.agent-voice-notify\events.jsonl`。只有 Edge TTS 会把要朗读的文本发到微软的语音接口；选 `engine: sapi` 可以完全离线。
