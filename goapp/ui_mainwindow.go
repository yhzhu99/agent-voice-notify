package main

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

type mainTab struct {
	id    string
	group string
	label string
	icon  *ui.SVG
}

var mainTabs = []mainTab{
	{id: "notify", group: "设置", label: "通知与语音", icon: icVolume},
	{id: "summary", group: "设置", label: "播报与摘要", icon: icSpark},
	{id: "hooks", group: "集成与观测", label: "Hooks 集成", icon: icLink},
	{id: "activity", group: "集成与观测", label: "实时与记录", icon: icClock},
}

func tabMeta(id string) mainTab {
	for _, t := range mainTabs {
		if t.id == id {
			return t
		}
	}
	return mainTabs[0]
}

// MainWindowView renders the full Apple / Swiss Minimalism native desktop console.
type MainWindowView struct {
	State *appState
}

func (m *MainWindowView) View(c *ui.Context) {
	c.SetTheme(avnTheme)
	s := m.State
	cfg := s.getConfig()
	now := time.Now()
	isPaused := paused(cfg)
	activeTab := s.activeTab()
	meta := tabMeta(activeTab)
	running := s.runningSnapshot()
	events := s.recentEvents(50)
	hooks := s.hooksSnapshot()
	ttsStatus := s.tts.Status()
	queueLen := s.tts.QueueLen()
	toastText, toastBad := s.currentToast(now)

	ui.Row(c).Fill().Background(palette.canvas).Children(func() {
		// Left Sidebar
		m.renderSidebar(c, cfg, isPaused, activeTab, running, events, hooks, ttsStatus, queueLen)

		// Right Main Shell
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Background(palette.canvas).Children(func() {
			// Fixed Topbar
			ui.Row(c).
				FillWidth().
				Height(54).
				Padding(0, 24).
				AlignItems(ui.Center).
				Gap(10).
				Background(palette.surface).
				Shrink(0).
				Children(func() {
					ui.Text(c, meta.group).FontSize(13).TextColor(palette.muted).SingleLine()
					ui.Text(c, "/").FontSize(13).TextColor(palette.borderHover).SingleLine()
					ui.Text(c, meta.label).FontSize(14).FontWeight(600).TextColor(palette.ink).SingleLine()
					ui.Spacer(c)

					if isPaused {
						until := time.UnixMilli(cfg.PausedUntil).Format("15:04")
						ui.Row(c).
							AlignItems(ui.Center).
							Gap(7).
							Padding(3, 9).
							Radius(999).
							Background(palette.warnSoft).
							Border(1, palette.warnBorder).
							Shrink(0).
							Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(palette.warn).Shrink(0)
								ui.Text(c, "暂停至 "+until).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(palette.warnText).SingleLine()
								resBtn := ui.ButtonBase(c).Key("top-resume").Padding(1, 5).Radius(4).Cursor(ui.CursorPointer)
								if resBtn.Hovered() {
									resBtn = resBtn.Background(palette.warnBorder.Alpha(0.45))
								}
								resBtn.Children(func() {
									ui.Text(c, "恢复").FontSize(11).FontWeight(600).TextColor(palette.warnText).SingleLine()
								})
								if resBtn.Clicked() {
									s.pause(0)
								}
							})
					}

					if toastText != "" {
						bg, bd, fg := palette.okSoft, palette.okBorder, palette.okText
						if toastBad {
							bg, bd, fg = palette.badSoft, palette.badBorder, palette.badText
						}
						subtleTag(c, toastText, bg, bd, fg)
					}
				})
			hairline(c)

			// Scrollable Pane Content
			ui.Scroll(c).Key("main-scroll-" + activeTab).Grow(1).MinHeight(0).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Padding(15, 24, 22, 24).Gap(11).Children(func() {
					switch activeTab {
					case "summary":
						m.renderSummaryTab(c, cfg)
					case "hooks":
						m.renderHooksTab(c, hooks)
					case "activity":
						m.renderActivityTab(c, running, events, now)
					default:
						m.renderNotifyTab(c, cfg, isPaused, ttsStatus)
					}
				})
			})
		})
	})
}

func (m *MainWindowView) renderSidebar(
	c *ui.Context,
	cfg Config,
	isPaused bool,
	activeTab string,
	running []RunningAgent,
	events []Event,
	hooks []HookStatus,
	ttsStatus TTSStatus,
	queueLen int,
) {
	s := m.State
	ui.Column(c).
		Width(212).
		FillHeight().
		Background(palette.sidebar).
		Shrink(0).
		Children(func() {
			// Brand header
			ui.Row(c).
				FillWidth().
				Height(54).
				Padding(0, 14).
				AlignItems(ui.Center).
				Gap(9).
				Shrink(0).
				Children(func() {
					if bmp := getAppIconBitmap(); bmp != nil {
						ui.Image(c, bmp).Size(24, 24).Radius(6).Shrink(0)
					}
					ui.Text(c, "Agent Voice Notify").
						FontSize(13.5).
						FontWeight(600).
						LetterSpacing(-0.15).
						TextColor(palette.ink).
						SingleLine().
						Ellipsis("…")
				})

			// Navigation list
			ui.Column(c).FillWidth().Padding(4, 10, 10, 10).Gap(2).Children(func() {
				lastGroup := ""
				for _, tab := range mainTabs {
					if tab.group != lastGroup {
						topPad := float32(10)
						if lastGroup == "" {
							topPad = 2
						}
						ui.Text(c, tab.group).
							FontSize(11).
							FontWeight(500).
							TextColor(palette.muted).
							Padding(topPad, 8, 4, 8).
							SingleLine()
						lastGroup = tab.group
					}
					isActive := tab.id == activeTab
					btn := ui.ButtonBase(c).
						Key("nav-"+tab.id).
						FillWidth().
						Height(34).
						Padding(0, 10).
						Gap(9).
						Radius(8).
						AlignItems(ui.Center).
						Cursor(ui.CursorPointer)
					if isActive {
						btn = btn.
							Background(palette.surface).
							Shadow(0, 1, 2, 0, ui.RGBA(15, 23, 42, 0.06)).
							Border(1, palette.borderSoft)
					} else if btn.Hovered() {
						btn = btn.Background(ui.RGBA(15, 23, 42, 0.045))
					}
					iconColor := palette.muted
					textColor := palette.secondary
					if isActive || btn.Hovered() {
						iconColor = palette.ink
						textColor = palette.ink
					}
					btn.Children(func() {
						ui.Icon(c, tab.icon).Size(15, 15).TextColor(iconColor).Shrink(0)
						ui.Text(c, tab.label).
							Grow(1).MinWidth(0).
							FontSize(13).
							FontWeight(500).
							TextColor(textColor).
							SingleLine()
						m.renderNavBadge(c, tab.id, cfg, isPaused, running, events, hooks)
					})
					if btn.Clicked() {
						s.setActiveTab(tab.id)
					}
				}
			})

			ui.Spacer(c)

			// Sidebar bottom status card
			ui.Box(c).FillWidth().Padding(0, 10, 12, 10).Shrink(0).Children(func() {
				ui.Column(c).
					FillWidth().
					Padding(10, 11).
					Gap(4).
					Background(palette.surface).
					Border(1, palette.border).
					Radius(9).
					Children(func() {
						dotColor := palette.ok
						stateLabel := "监听中"
						if !cfg.Enabled {
							dotColor = palette.switchOff
							stateLabel = "已关闭"
						} else if isPaused {
							dotColor = palette.warn
							stateLabel = "暂停中"
						}
						ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
							ui.Box(c).Size(7, 7).Radius(3.5).Background(dotColor).Shrink(0)
							ui.Text(c, stateLabel).FontSize(12).FontWeight(500).TextColor(palette.ink).SingleLine()
							ui.Spacer(c)
							ui.Text(c, fmt.Sprintf("队列 %d", queueLen)).
								FontSize(11).FontFeatures("tnum").TextColor(palette.muted).SingleLine()
						})
						ui.Text(c, formatEngineName(ttsStatus)).
							FontSize(11).TextColor(palette.muted).SingleLine().Ellipsis("…")
					})
			})
		})
	// Vertical sidebar divider
	ui.Box(c).Width(1).FillHeight().Background(palette.border).Shrink(0)
}

func (m *MainWindowView) renderNavBadge(
	c *ui.Context,
	tabID string,
	cfg Config,
	isPaused bool,
	running []RunningAgent,
	events []Event,
	hooks []HookStatus,
) {
	switch tabID {
	case "notify":
		dot := palette.ok
		if !cfg.Enabled {
			dot = palette.switchOff
		} else if isPaused {
			dot = palette.warn
		}
		ui.Box(c).Size(7, 7).Radius(3.5).Background(dot).Shrink(0)
	case "summary":
		tag := "AI"
		if cfg.Summary.Mode == "local" {
			tag = "本地"
		}
		ui.Text(c, tag).FontSize(11).FontWeight(500).TextColor(palette.muted).SingleLine()
	case "hooks":
		installed := 0
		for _, h := range hooks {
			if h.Installed {
				installed++
			}
		}
		fg := palette.muted
		if len(hooks) > 0 && installed < len(hooks) {
			fg = palette.warn
		}
		ui.Text(c, fmt.Sprintf("%d/%d", installed, len(hooks))).
			FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(fg).SingleLine()
	case "activity":
		if len(running) > 0 {
			subtleTag(c, fmt.Sprintf("%d 运行", len(running)), palette.okSoft, palette.okBorder, palette.okText)
		} else {
			ui.Text(c, fmt.Sprintf("%d", len(events))).
				FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(palette.muted).SingleLine()
		}
	}
}

func (m *MainWindowView) renderNotifyTab(c *ui.Context, cfg Config, isPaused bool, ttsStatus TTSStatus) {
	s := m.State
	ui.Text(c, "当编码 Agent 完成当前轮次时，通过系统默认音频设备播报简短中文提示。").
		FontSize(12.5).TextColor(palette.secondary)

	if ttsStatus.Error != "" {
		ui.Row(c).
			FillWidth().
			Padding(10, 13).
			Gap(8).
			AlignItems(ui.Center).
			Background(palette.warnSoft).
			Border(1, palette.warnBorder).
			Radius(9).
			Children(func() {
				ui.Icon(c, icWarn).Size(15, 15).TextColor(palette.warn).Shrink(0)
				ui.Text(c, "Edge TTS 暂不可用，已回退本地语音："+truncate(ttsStatus.Error, 96)).
					Grow(1).MinWidth(0).FontSize(12).TextColor(palette.warnText)
			})
	}

	// Section 1: Master Controls
	m.sectionHeader(c, "主控制", nil)
	m.card(c, func() {
		// Master Switch
		desc := "正常监听中，收到 Agent 结束事件后自动播报"
		if !cfg.Enabled {
			desc = "总开关已关闭，收到 Agent 事件后不会播报语音"
		} else if isPaused {
			desc = "临时免打扰中，将于 " + time.UnixMilli(cfg.PausedUntil).Format("15:04") + " 自动恢复"
		}
		m.settingRow(c, "启用语音通知", desc, func() {
			if appleSwitch(c, "win-enabled", cfg.Enabled) {
				s.setEnabled(!cfg.Enabled)
			}
		})
		hairline(c)

		// Temporary Do Not Disturb
		m.settingRow(c, "临时免打扰", "在会议或专注时段暂时静音，到期自动恢复", func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Shrink(0).Children(func() {
				if outlineButton(c, "win-pause30", icMoon, "暂停 30 分钟", true, false) {
					s.pause(30)
				}
				if outlineButton(c, "win-pause60", nil, "1 小时", true, false) {
					s.pause(60)
				}
				if isPaused {
					if tintedButton(c, "win-resume", icPlay, "立即恢复", palette.warnSoft, palette.warnBorder, palette.warnText, true) {
						s.pause(0)
					}
				}
			})
		})
		hairline(c)

		// Open at Login
		openAtLogin := s.isOpenAtLogin()
		m.settingRow(c, "开机自启动", "登录系统后自动在菜单栏/托盘常驻运行", func() {
			if appleSwitch(c, "win-autostart", openAtLogin) {
				s.setOpenAtLogin(!openAtLogin)
			}
		})
	})

	// Section 2: Voice Output
	m.sectionHeader(c, "语音输出", nil)
	m.card(c, func() {
		// Volume + Mute
		m.settingRow(c, "播报音量", "调整语音播放响度，点击左侧喇叭可一键静音", func() {
			ui.Box(c).Width(246).Shrink(0).Children(func() {
				volumeControlRow(c, "win-vol", cfg.Volume,
					func(v float64) { s.setVolume(v) },
					func() { s.toggleMute() },
				)
			})
		})
		hairline(c)

		// Speech Rate (0.5x - 2.0x)
		mult := math.Round((1+cfg.Rate/10)*10) / 10
		if mult < 0.5 {
			mult = 0.5
		}
		if mult > 2.0 {
			mult = 2.0
		}
		m.settingRow(c, "播报语速", "支持 0.5x – 2.0x 倍速，日常推荐 1.2x – 1.5x", func() {
			ui.Row(c).Width(246).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				// Align track start optically with the volume slider (which has a 26px mute icon).
				ui.Box(c).Size(26, 26).Center().Shrink(0).Children(func() {
					ui.Icon(c, icClock).Size(13.5, 13.5).TextColor(palette.muted)
				})
				val := mult
				sl := ui.Slider(c.Key("win-rate"), &val, 0.5, 2.0).Grow(1).MinWidth(80)
				if sl.Changed() {
					snapped := math.Round(val*10) / 10
					s.setRate((snapped - 1) * 10)
				}
				ui.Box(c).
					Width(44).
					Padding(2.5, 0).
					Radius(5).
					Background(palette.subtleBg).
					Border(1, palette.borderSoft).
					Center().
					Shrink(0).
					Children(func() {
						ui.Text(c, fmt.Sprintf("%.1fx", math.Round(val*10)/10)).
							FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(palette.secondary).SingleLine()
					})
			})
		})
		hairline(c)

		// Speech Engine segmented control
		engineVals := []string{"auto", "edge", "sapi"}
		engineLabels := []string{"自动优选", "Edge TTS", "本地语音"}
		curEngine := indexOf(engineVals, cfg.Engine)
		m.settingRow(c, "语音引擎", "首选在线 Edge TTS，离线时自动回退系统语音", func() {
			next := segmentedControl(c, "win-engine", engineLabels, curEngine, false, false)
			if next != curEngine {
				s.setEngine(engineVals[next])
			}
		})
	})

	// Section 3: Voice Test
	m.sectionHeader(c, "语音试听", nil)
	m.card(c, func() {
		ui.Row(c).FillWidth().Padding(13, 16).AlignItems(ui.Center).Gap(10).Children(func() {
			draft := s.getDraftTestText()
			in := ui.TextInput(c.Key("win-test-input"), &draft).
				Grow(1).MinWidth(0).
				Placeholder("输入试听文本，留空将播报默认测试语音…").
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						s.setDraftTestText(k.Text())
						s.testSpeech()
						return true
					}
					return false
				})
			if in.Changed() {
				s.setDraftTestText(draft)
			}
			if primaryButton(c, "win-test-btn", icPlay, "试听", false, false) {
				s.testSpeech()
			}
		})
		hairline(c)
		ui.Row(c).
			FillWidth().
			Padding(9, 16).
			AlignItems(ui.Center).
			Background(palette.subtleBg).
			Children(func() {
				ui.Text(c, "当前引擎："+formatEngineName(ttsStatus)).FontSize(11.5).TextColor(palette.muted).SingleLine()
				ui.Spacer(c)
				ui.Text(c, "系统默认输出设备").FontSize(11.5).TextColor(palette.muted).SingleLine()
			})
	})
}

func (m *MainWindowView) renderSummaryTab(c *ui.Context, cfg Config) {
	s := m.State
	ui.Text(c, "配置语音播报的详略粒度、触发筛选规则以及摘要生成方式。").
		FontSize(12.5).TextColor(palette.secondary)

	// Section 1: Announcement Policy
	m.sectionHeader(c, "播报规则", nil)
	m.card(c, func() {
		// Verbosity
		vVals := []string{"minimal", "standard", "detailed"}
		vLabels := []string{"极简", "标准", "详细"}
		vDesc := map[string]string{
			"minimal":  "仅播报 Agent 名称与状态",
			"standard": "播报 Agent、状态与一句中文结果摘要",
			"detailed": "播报完整摘要并附带本轮执行耗时",
		}[cfg.Verbosity]
		if vDesc == "" {
			vDesc = "控制播报信息的详略粒度"
		}
		curV := indexOf(vVals, cfg.Verbosity)
		m.settingRow(c, "播报详略", vDesc, func() {
			next := segmentedControl(c, "win-verbosity", vLabels, curV, false, false)
			if next != curV {
				s.setVerbosity(vVals[next])
			}
		})
		hairline(c)

		// Trigger
		tVals := []string{"every_turn", "long_task", "completion_only"}
		tLabels := []string{"每轮结束", "仅长任务", "关键状态"}
		tDesc := map[string]string{
			"every_turn":      "每轮 Agent 结束时播报",
			"long_task":       "仅播报耗时达到阈值的长任务",
			"completion_only": "出错或等待确认立即播报，正常完成仅播报长任务",
		}[cfg.Trigger]
		if tDesc == "" {
			tDesc = "按任务频率或耗时筛选需要播报的事件"
		}
		curT := indexOf(tVals, cfg.Trigger)
		m.settingRow(c, "触发时机", tDesc, func() {
			next := segmentedControl(c, "win-trigger", tLabels, curT, false, false)
			if next != curT {
				s.setTrigger(tVals[next])
			}
		})

		// Min duration slider when filtering by long tasks
		if cfg.Trigger != "every_turn" {
			hairline(c)
			minSec := cfg.MinDurationSec
			if minSec < 5 {
				minSec = 5
			}
			if minSec > 120 {
				minSec = 120
			}
			m.settingRow(c, "长任务阈值", "低于该耗时的常规回合将静默跳过", func() {
				ui.Row(c).Width(220).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
					val := minSec
					sl := ui.Slider(c.Key("win-min-dur"), &val, 5, 120).Grow(1).MinWidth(100)
					if sl.Changed() {
						snapped := math.Round(val/5) * 5
						s.setMinDuration(snapped)
					}
					ui.Box(c).
						Width(48).
						Padding(2.5, 0).
						Radius(5).
						Background(palette.subtleBg).
						Border(1, palette.borderSoft).
						Center().
						Shrink(0).
						Children(func() {
							ui.Text(c, fmt.Sprintf("%d 秒", int(math.Round(val/5)*5))).
								FontSize(11).FontWeight(500).FontFeatures("tnum").TextColor(palette.secondary).SingleLine()
						})
				})
			})
		}

		hairline(c)

		// Notify state toggles
		m.settingRow(c, "事件类型", "按回合结束状态选择是否需要语音提醒", func() {
			ui.Row(c).AlignItems(ui.Center).Gap(14).Shrink(0).Children(func() {
				m.inlineSwitchItem(c, "win-st-completed", "完成", cfg.Notify.Completed, func(v bool) {
					s.setNotifyFlags(v, cfg.Notify.Blocked, cfg.Notify.Error)
				})
				m.inlineSwitchItem(c, "win-st-blocked", "待确认", cfg.Notify.Blocked, func(v bool) {
					s.setNotifyFlags(cfg.Notify.Completed, v, cfg.Notify.Error)
				})
				m.inlineSwitchItem(c, "win-st-error", "出错", cfg.Notify.Error, func(v bool) {
					s.setNotifyFlags(cfg.Notify.Completed, cfg.Notify.Blocked, v)
				})
			})
		})
		hairline(c)

		// Quiet Hours
		qDesc := "在设定时段内自动静音"
		if cfg.QuietHours.Enabled {
			qDesc = fmt.Sprintf("每日 %s – %s 自动静音", cfg.QuietHours.Start, cfg.QuietHours.End)
		}
		m.settingRow(c, "夜间免打扰", qDesc, func() {
			ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
				if cfg.QuietHours.Enabled {
					startDraft, endDraft := s.getDraftQuietHours()
					inStart := ui.TextInput(c.Key("win-quiet-start"), &startDraft).Width(68).Placeholder("23:00")
					if inStart.Changed() {
						s.setQuietHours(true, startDraft, endDraft)
					}
					ui.Text(c, "–").FontSize(12).TextColor(palette.muted).SingleLine()
					inEnd := ui.TextInput(c.Key("win-quiet-end"), &endDraft).Width(68).Placeholder("08:00")
					if inEnd.Changed() {
						s.setQuietHours(true, startDraft, endDraft)
					}
				}
				if appleSwitch(c, "win-quiet-enabled", cfg.QuietHours.Enabled) {
					startDraft, endDraft := s.getDraftQuietHours()
					s.setQuietHours(!cfg.QuietHours.Enabled, startDraft, endDraft)
				}
			})
		})
	})

	// Section 2: Intelligent Summary
	m.sectionHeader(c, "智能摘要", nil)
	m.card(c, func() {
		modeVals := []string{"deepseek", "local"}
		modeLabels := []string{"智能摘要", "本地截取"}
		curMode := indexOf(modeVals, cfg.Summary.Mode)
		m.settingRow(c, "摘要方式", "调用大模型提炼简短中文结论，或直接截取本地首句", func() {
			next := segmentedControl(c, "win-summary-mode", modeLabels, curMode, false, false)
			if next != curMode {
				s.setSummaryMode(modeVals[next])
			}
		})

		if cfg.Summary.Mode != "local" {
			baseURL, model, apiKey := s.getDraftSummary()
			hairline(c)
			m.settingRow(c, "接口地址", "兼容 OpenAI Chat Completions 接口，支持本地网关", func() {
				in := ui.TextInput(c.Key("win-summary-base"), &baseURL).
					Width(264).
					Placeholder("https://api.deepseek.com")
				if in.Changed() {
					s.setSummaryFields(baseURL, model, apiKey)
				}
			})
			hairline(c)
			m.settingRow(c, "摘要模型", "推荐使用低延迟轻量模型（如 deepseek-flash）", func() {
				in := ui.TextInput(c.Key("win-summary-model"), &model).
					Width(264).
					Placeholder("deepseek-flash")
				if in.Changed() {
					s.setSummaryFields(baseURL, model, apiKey)
				}
			})
			hairline(c)
			showKey := s.isAPIKeyVisible()
			m.settingRow(c, "API Key", "仅保存在本机 ~/.agent-voice-notify/config.json", func() {
				ui.Row(c).Width(264).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
					in := ui.TextInput(c.Key("win-summary-key"), &apiKey).
						Grow(1).MinWidth(0).
						Placeholder("sk-...")
					if !showKey {
						in = in.Password()
					}
					if in.Changed() {
						s.setSummaryFields(baseURL, model, apiKey)
					}
					eyeIcon := icEye
					eyeTip := "显示 API Key"
					if showKey {
						eyeIcon = icEyeOff
						eyeTip = "隐藏 API Key"
					}
					if smallIconButton(c, "win-toggle-key", eyeIcon, eyeTip, showKey) {
						s.toggleAPIKeyVisible()
					}
				})
			})
		}
	})

	// Calm info callout
	ui.Row(c).
		FillWidth().
		Padding(10, 13).
		Gap(8).
		AlignItems(ui.Center).
		Background(palette.subtleBg).
		Border(1, palette.border).
		Radius(9).
		Children(func() {
			ui.Icon(c, icInfo).Size(14, 14).TextColor(palette.muted).Shrink(0)
			ui.Text(c, "摘要仅读取最后一条回复或工作记录，不会朗读本地项目路径，也不会复述你的提示词。").
				Grow(1).MinWidth(0).FontSize(12).TextColor(palette.secondary)
		})
}

func (m *MainWindowView) renderHooksTab(c *ui.Context, hooks []HookStatus) {
	s := m.State
	ui.Text(c, "自动为本机编码 Agent 配置生命周期回调与实时状态感知，启动时按需幂等修复，不破坏已有配置。").
		FontSize(12.5).TextColor(palette.secondary)

	var localHooks, wslHooks []HookStatus
	codexWarning := ""
	for _, h := range hooks {
		if strings.HasPrefix(h.Agent, "wsl") {
			wslHooks = append(wslHooks, h)
		} else {
			localHooks = append(localHooks, h)
			if h.Agent == "codex" && h.Note != "" {
				codexWarning = h.Note
			}
		}
	}

	if codexWarning != "" {
		ui.Row(c).
			FillWidth().
			Padding(10, 13).
			Gap(8).
			AlignItems(ui.Center).
			Background(palette.warnSoft).
			Border(1, palette.warnBorder).
			Radius(9).
			Children(func() {
				ui.Icon(c, icWarn).Size(15, 15).TextColor(palette.warn).Shrink(0)
				ui.Text(c, "Codex："+codexWarning).Grow(1).MinWidth(0).FontSize(12).TextColor(palette.warnText)
			})
	}

	envLabel := "macOS 环境"
	if runtime.GOOS == "windows" {
		envLabel = "Windows 环境"
	} else if runtime.GOOS == "linux" {
		envLabel = "Linux 环境"
	}

	localInstalled := 0
	for _, h := range localHooks {
		if h.Installed {
			localInstalled++
		}
	}

	m.sectionHeader(c, envLabel, func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Shrink(0).Children(func() {
			bg, bd, fg := palette.okSoft, palette.okBorder, palette.okText
			if localInstalled < len(localHooks) {
				bg, bd, fg = palette.warnSoft, palette.warnBorder, palette.warnText
			}
			subtleTag(c, fmt.Sprintf("%d/%d 已就绪", localInstalled, len(localHooks)), bg, bd, fg)
			installing := s.isInstallingHooks()
			btnLabel := "安装 / 修复 Hooks"
			if installing {
				btnLabel = "同步中…"
			}
			if primaryButton(c, "win-install-hooks", icReload, btnLabel, true, installing) {
				s.installHooksAsync()
			}
		})
	})

	m.card(c, func() {
		for i, h := range localHooks {
			if i > 0 {
				hairline(c)
			}
			m.renderHookItem(c, h)
		}
	})

	if runtime.GOOS == "windows" && len(wslHooks) > 0 {
		// Group WSL hooks by distro preserving order.
		var distroOrder []string
		grouped := map[string][]HookStatus{}
		for _, h := range wslHooks {
			d := h.Note
			if d == "" {
				d = "WSL"
			}
			if _, ok := grouped[d]; !ok {
				distroOrder = append(distroOrder, d)
			}
			grouped[d] = append(grouped[d], h)
		}
		for _, distro := range distroOrder {
			items := grouped[distro]
			cnt := 0
			for _, it := range items {
				if it.Installed {
					cnt++
				}
			}
			title := "WSL 环境 · " + distro
			if distro == "WSL" {
				title = "WSL 环境"
			}
			m.sectionHeader(c, title, func() {
				bg, bd, fg := palette.okSoft, palette.okBorder, palette.okText
				if cnt < len(items) {
					bg, bd, fg = palette.warnSoft, palette.warnBorder, palette.warnText
				}
				subtleTag(c, fmt.Sprintf("%d/%d", cnt, len(items)), bg, bd, fg)
			})
			m.card(c, func() {
				for i, it := range items {
					if i > 0 {
						hairline(c)
					}
					m.renderHookItem(c, it)
				}
			})
		}
	}
}

func (m *MainWindowView) renderHookItem(c *ui.Context, h HookStatus) {
	ui.Row(c).FillWidth().Padding(11, 16).AlignItems(ui.Center).Gap(12).Children(func() {
		agentBadge(c, h.Agent, h.Label, false)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
				ui.Text(c, h.Label).FontSize(13).FontWeight(600).TextColor(palette.ink).SingleLine()
				if h.LiveMode != "" {
					subtleTag(c, h.LiveMode, palette.subtleBg, palette.borderSoft, palette.secondary)
				}
				if h.Agent == "codex" && h.Note != "" {
					subtleTag(c, h.Note, palette.warnSoft, palette.warnBorder, palette.warnText)
				}
			})
			if p := shortHomePath(h.File); p != "" {
				ui.Text(c, p).FontSize(11.5).TextColor(palette.muted).SingleLine().Ellipsis("…")
			}
		})
		if h.Installed {
			statusPill(c, palette.ok, palette.okSoft, palette.okBorder, palette.okText, "已安装")
		} else {
			statusPill(c, palette.switchOff, palette.subtleBg, palette.border, palette.muted, "未安装")
		}
	})
}

func (m *MainWindowView) renderActivityTab(c *ui.Context, running []RunningAgent, events []Event, now time.Time) {
	s := m.State
	ui.Text(c, "实时查看正在执行的编码 Agent，以及最近完成回合的播报摘要与重播入口。").
		FontSize(12.5).TextColor(palette.secondary)

	// Section 1: Running Agents
	m.sectionHeader(c, "运行中的 Agent", func() {
		if len(running) > 0 {
			subtleTag(c, fmt.Sprintf("%d 个运行中", len(running)), palette.okSoft, palette.okBorder, palette.okText)
		} else {
			ui.Text(c, "当前空闲").FontSize(11.5).TextColor(palette.muted).SingleLine()
		}
	})
	m.card(c, func() {
		if len(running) == 0 {
			ui.Row(c).FillWidth().Padding(16, 16).AlignItems(ui.Center).Gap(9).Children(func() {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(palette.switchOff).Shrink(0)
				ui.Text(c, "当前没有正在执行的编码 Agent；收到开始信号后会自动出现在这里。").
					FontSize(12).TextColor(palette.muted)
			})
			return
		}
		for i, item := range running {
			if i > 0 {
				hairline(c)
			}
			ui.Row(c).Key("win-run-"+item.Key).FillWidth().Padding(12, 16).AlignItems(ui.Center).Gap(11).Children(func() {
				breathingDot(c, "win-dot-"+item.Key, palette.ok, true)
				agentBadge(c, item.Agent, item.Label, false)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
						ui.Text(c, item.Label).FontSize(13).FontWeight(600).TextColor(palette.ink).SingleLine()
						srcLabel := "生命周期 Hook"
						if item.Source == "probe" {
							srcLabel = "实时探测"
						}
						subtleTag(c, srcLabel, palette.subtleBg, palette.borderSoft, palette.secondary)
					})
					proj := item.Project
					if proj == "" || proj == "unknown" {
						proj = "工作区任务"
					}
					if item.Cwd != "" {
						proj = proj + " · " + shortHomePath(item.Cwd)
					}
					ui.Text(c, proj).FontSize(11.5).TextColor(palette.muted).SingleLine().Ellipsis("…")
				})
				ui.Text(c, elapsedLabel(item.StartedAt, now)).
					FontSize(12.5).FontWeight(500).FontFeatures("tnum").TextColor(palette.okText).SingleLine()
				if outlineButton(c, "win-dismiss-"+item.Key, nil, "移除", true, false) {
					s.dismissRunning(item.Key)
				}
			})
		}
	})

	// Section 2: Recently Finished Announcements
	title := "最近播报"
	if len(events) > 0 {
		title = fmt.Sprintf("最近播报（%d 条）", len(events))
	}
	m.sectionHeader(c, title, func() {
		if outlineButton(c, "win-refresh-events", icReload, "刷新", true, false) {
			s.refreshAll()
			s.setToast("已刷新记录", false)
		}
	})
	m.card(c, func() {
		if len(events) == 0 {
			ui.Column(c).FillWidth().Padding(32, 20).Center().Gap(5).Children(func() {
				ui.Text(c, "还没有播报记录").FontSize(13).FontWeight(600).TextColor(palette.secondary).SingleLine()
				ui.Text(c, "可在「通知与语音」中点击试听，或等待 Agent 完成一轮任务。").
					FontSize(12).TextColor(palette.muted).SingleLine()
			})
			return
		}
		for i, ev := range events {
			if i > 0 {
				hairline(c)
			}
			m.renderEventRow(c, ev, now)
		}
	})
}

func (m *MainWindowView) renderEventRow(c *ui.Context, ev Event, now time.Time) {
	name := label(ev)
	stLabel, stBg, stBorder, stFg := eventStateColors(ev)
	ui.Row(c).Key("win-ev-"+ev.ID).FillWidth().Padding(12, 16).AlignItems(ui.Start).Gap(12).Children(func() {
		agentBadge(c, ev.Agent, name, false)
		ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(palette.ink).SingleLine()
				if ev.Project != "" && ev.Project != "unknown" {
					subtleTag(c, ev.Project, palette.subtleBg, palette.borderSoft, palette.secondary)
				}
				if ev.Distro != "" {
					subtleTag(c, "WSL · "+ev.Distro, palette.subtleBg, palette.borderSoft, palette.secondary)
				}
				subtleTag(c, stLabel, stBg, stBorder, stFg)
				if dur := shortDurationBadge(ev.DurationMs); dur != "" {
					subtleTag(c, "用时 "+dur, palette.subtleBg, palette.borderSoft, palette.muted)
				}
				ui.Spacer(c)
				ui.Text(c, relativeTimeLabel(ev.TS, now)+" · "+clockTimeLabel(ev.TS, now)).
					FontSize(11).FontFeatures("tnum").TextColor(palette.muted).SingleLine()
			})
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
				bodyText := strings.TrimSpace(ev.Text)
				if bodyText == "" {
					bodyText = strings.TrimSpace(ev.Message)
				}
				ui.Text(c, bodyText).
					Grow(1).MinWidth(0).
					FontSize(12.5).
					LineHeight(1.5).
					TextColor(palette.secondary)
				if replayPillButton(c, "win-replay-"+ev.ID) {
					m.State.replayEvent(ev)
				}
			})
		})
	})
}

func (m *MainWindowView) sectionHeader(c *ui.Context, title string, right func()) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(4, 2, 0, 2).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(palette.secondary).SingleLine()
		ui.Spacer(c)
		if right != nil {
			right()
		}
	})
}

func (m *MainWindowView) card(c *ui.Context, fn func()) {
	ui.Column(c).
		FillWidth().
		Background(palette.surface).
		Border(1, palette.border).
		Radius(10).
		Children(fn)
}

func (m *MainWindowView) settingRow(c *ui.Context, title, desc string, control func()) {
	ui.Row(c).FillWidth().Padding(11, 16).AlignItems(ui.Center).Gap(16).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(palette.ink).SingleLine()
			if desc != "" {
				ui.Text(c, desc).FontSize(12).TextColor(palette.muted)
			}
		})
		if control != nil {
			control()
		}
	})
}

func (m *MainWindowView) inlineSwitchItem(c *ui.Context, key, label string, on bool, onChange func(bool)) {
	ui.Row(c).AlignItems(ui.Center).Gap(6).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(palette.secondary).SingleLine()
		if appleSwitch(c, key, on) && onChange != nil {
			onChange(!on)
		}
	})
}
