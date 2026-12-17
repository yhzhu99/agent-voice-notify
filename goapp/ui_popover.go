package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
)

// PopoverView renders the Menu Bar NSPopover / tray flyout with quick controls,
// live running agents, and recently finished announcements with one-click replay.
type PopoverView struct {
	State *appState
}

func (p *PopoverView) View(c *ui.Context) {
	c.SetTheme(avnTheme)
	s := p.State
	cfg := s.getConfig()
	now := time.Now()
	isPaused := paused(cfg)
	running := s.runningSnapshot()
	recent := s.recentEvents(4)
	openAtLogin := s.isOpenAtLogin()

	ui.Column(c).Fill().Background(palette.canvas).Children(func() {
		// 1. Header: Title + Status Pill + Master Apple Switch
		ui.Row(c).
			FillWidth().
			Padding(13, 15, 11, 15).
			AlignItems(ui.Center).
			Gap(10).
			Background(palette.surface).
			Shrink(0).
			Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
						if bmp := getAppIconBitmap(); bmp != nil {
							ui.Image(c, bmp).Size(19, 19).Radius(5).Shrink(0)
						}
						ui.Text(c, "Agent Voice Notify").
							FontSize(14).
							FontWeight(600).
							LetterSpacing(-0.2).
							TextColor(palette.ink).
							SingleLine()
					})
					ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
						switch {
						case !cfg.Enabled:
							statusPill(c, palette.muted, palette.subtleBg, palette.border, palette.secondary, "播报已关闭")
						case isPaused:
							until := time.UnixMilli(cfg.PausedUntil).Format("15:04")
							statusPill(c, palette.warn, palette.warnSoft, palette.warnBorder, palette.warnText, "暂停至 "+until)
						default:
							statusPill(c, palette.ok, palette.okSoft, palette.okBorder, palette.okText, "监听播报中")
						}
					})
				})
				if appleSwitch(c, "pop-master-enabled", cfg.Enabled) {
					s.setEnabled(!cfg.Enabled)
				}
			})
		hairline(c)

		// 2. Quick Controls Card
		ui.Box(c).FillWidth().Padding(10, 12, 6, 12).Shrink(0).Children(func() {
			ui.Column(c).
				FillWidth().
				Padding(10, 12).
				Gap(9).
				Background(palette.surface).
				Border(1, palette.border).
				Radius(10).
				Children(func() {
					// Volume + Mute quick slider
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, "音量").FontSize(11.5).FontWeight(500).TextColor(palette.secondary).Width(30).SingleLine()
						volumeControlRow(c, "pop-vol", cfg.Volume,
							func(v float64) { s.setVolume(v) },
							func() { s.toggleMute() },
						)
					})

					// Summary mode segmented control (LLM vs Local)
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
						ui.Text(c, "摘要").FontSize(11.5).FontWeight(500).TextColor(palette.secondary).Width(30).SingleLine()
						modeIdx := 0
						if cfg.Summary.Mode == "local" {
							modeIdx = 1
						}
						ui.Box(c).Grow(1).MinWidth(0).Children(func() {
							next := segmentedControl(c, "pop-summary", []string{"智能摘要", "本地截取"}, modeIdx, true, true)
							if next != modeIdx {
								if next == 1 {
									s.setSummaryMode("local")
								} else {
									s.setSummaryMode("deepseek")
								}
							}
						})
					})

					// Tactile quick actions row: Pause/Resume, Preview, Open at Login
					ui.Row(c).FillWidth().Gap(6).Children(func() {
						if isPaused {
							btn := ui.ButtonBase(c).
								Key("pop-resume").
								Grow(1).MinWidth(0).
								Padding(5.5, 8).
								Gap(4).
								Radius(7).
								Background(palette.warnSoft).
								Border(1, palette.warnBorder).
								Cursor(ui.CursorPointer).
								Center()
							if btn.Hovered() {
								btn = btn.Border(1, palette.warn)
							}
							btn.Children(func() {
								ui.Icon(c, icPlay).Size(11.5, 11.5).TextColor(palette.warnText)
								ui.Text(c, "恢复播报").FontSize(11.5).FontWeight(500).TextColor(palette.warnText).SingleLine()
							})
							if btn.Clicked() {
								s.pause(0)
							}
						} else {
							btn := ui.ButtonBase(c).
								Key("pop-pause30").
								Grow(1).MinWidth(0).
								Padding(5.5, 8).
								Gap(4).
								Radius(7).
								Background(palette.subtleBg).
								Border(1, palette.border).
								Cursor(ui.CursorPointer).
								Center()
							if btn.Hovered() {
								btn = btn.Background(palette.surfaceHover).Border(1, palette.borderHover)
							}
							btn.Children(func() {
								ui.Icon(c, icMoon).Size(11.5, 11.5).TextColor(palette.secondary)
								ui.Text(c, "暂停 30 分").FontSize(11.5).FontWeight(500).TextColor(palette.ink).SingleLine()
							})
							if btn.Clicked() {
								s.pause(30)
							}
						}

						// Test speech
						testBtn := ui.ButtonBase(c).
							Key("pop-test").
							Padding(5.5, 11).
							Gap(4).
							Radius(7).
							Background(palette.subtleBg).
							Border(1, palette.border).
							Cursor(ui.CursorPointer).
							Center().
							Shrink(0)
						if testBtn.Hovered() {
							testBtn = testBtn.Background(palette.surfaceHover).Border(1, palette.borderHover)
						}
						testBtn.Children(func() {
							ui.Icon(c, icPlay).Size(11.5, 11.5).TextColor(palette.accent)
							ui.Text(c, "试听").FontSize(11.5).FontWeight(500).TextColor(palette.ink).SingleLine()
						})
						if testBtn.Clicked() {
							s.speakSample()
						}

						// Open at login toggle chip
						loginBg, loginBorder, loginDot, loginText := palette.subtleBg, palette.border, palette.switchOff, palette.secondary
						if openAtLogin {
							loginBg, loginBorder, loginDot, loginText = palette.accentSoft, palette.accentBorder, palette.accent, palette.accent
						}
						loginBtn := ui.ButtonBase(c).
							Key("pop-autostart").
							Padding(5.5, 10).
							Gap(5).
							Radius(7).
							Background(loginBg).
							Border(1, loginBorder).
							Cursor(ui.CursorPointer).
							Center().
							Shrink(0).
							Tooltip("切换登录时自动启动")
						if loginBtn.Hovered() {
							loginBtn = loginBtn.Border(1, palette.borderHover)
						}
						loginBtn.Children(func() {
							ui.Box(c).Size(6, 6).Radius(3).Background(loginDot).Shrink(0)
							ui.Text(c, "开机自启").FontSize(11.5).FontWeight(500).TextColor(loginText).SingleLine()
						})
						if loginBtn.Clicked() {
							s.setOpenAtLogin(!openAtLogin)
						}
					})
				})
		})

		// 3. Scrollable Live Feed: Running Agents + Recently Finished
		ui.Scroll(c).Key("popover-feed-scroll").Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 12, 10, 12).Gap(10).Children(func() {
				// 3A. Running Agents
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
						ui.Text(c, "运行中").FontSize(11.5).FontWeight(600).TextColor(palette.secondary).SingleLine()
						ui.Spacer(c)
						if len(running) > 0 {
							ui.Text(c, fmt.Sprintf("%d 个任务", len(running))).
								FontSize(10.5).FontFeatures("tnum").TextColor(palette.okText).SingleLine()
						} else {
							ui.Text(c, "空闲").FontSize(10.5).TextColor(palette.muted).SingleLine()
						}
					})

					if len(running) == 0 {
						ui.Row(c).
							FillWidth().
							Padding(9, 11).
							AlignItems(ui.Center).
							Gap(8).
							Background(palette.surface).
							Border(1, palette.border).
							Radius(9).
							Children(func() {
								ui.Box(c).Size(6, 6).Radius(3).Background(palette.switchOff).Shrink(0)
								ui.Text(c, "当前没有正在执行的编码 Agent").
									FontSize(11.5).TextColor(palette.muted).SingleLine()
							})
					} else {
						for _, item := range running {
							p.renderRunningRow(c, item, now)
						}
					}
				})

				// 3B. Recently Finished
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
						ui.Text(c, "刚结束").FontSize(11.5).FontWeight(600).TextColor(palette.secondary).SingleLine()
						ui.Spacer(c)
						allBtn := ui.ButtonBase(c).Key("pop-all-history").Padding(1, 4).Radius(4).Cursor(ui.CursorPointer)
						fg := palette.muted
						if allBtn.Hovered() {
							fg = palette.accent
						}
						allBtn.Children(func() {
							ui.Text(c, "全部记录").FontSize(10.5).FontWeight(500).TextColor(fg).SingleLine()
						})
						if allBtn.Clicked() {
							s.showTab("activity")
						}
					})

					if len(recent) == 0 {
						ui.Box(c).
							FillWidth().
							Padding(14, 12).
							Background(palette.surface).
							Border(1, palette.border).
							Radius(9).
							Center().
							Children(func() {
								ui.Text(c, "Agent 完成一轮任务后将在此预览播报摘要").
									FontSize(11.5).TextColor(palette.muted).SingleLine()
							})
					} else {
						for _, ev := range recent {
							p.renderFinishedCard(c, ev, now)
						}
					}
				})
			})
		})

		// 4. Footer Bar
		hairline(c)
		ui.Row(c).
			FillWidth().
			Padding(10, 12).
			Gap(8).
			AlignItems(ui.Center).
			Background(palette.surface).
			Shrink(0).
			Children(func() {
				openBtn := ui.ButtonBase(c).
					Key("pop-open-settings").
					Grow(1).MinWidth(0).
					Padding(7, 12).
					Gap(6).
					Radius(8).
					Background(palette.accent).
					Cursor(ui.CursorPointer).
					Center()
				if openBtn.Pressed() {
					openBtn = openBtn.Background(palette.accentPressed)
				} else if openBtn.Hovered() {
					openBtn = openBtn.Background(palette.accentHover)
				}
				openBtn.Children(func() {
					ui.Icon(c, icSlider).Size(13, 13).TextColor(palette.surface)
					ui.Text(c, "打开完整设置").FontSize(12).FontWeight(500).TextColor(palette.surface).SingleLine()
				})
				if openBtn.Clicked() {
					s.show()
				}

				if outlineButton(c, "pop-quit", nil, "退出", true, false) {
					s.quit()
				}
			})
	})
}

func (p *PopoverView) renderRunningRow(c *ui.Context, item RunningAgent, now time.Time) {
	ui.Row(c).
		Key("pop-run-"+item.Key).
		FillWidth().
		Padding(8, 10).
		Gap(8).
		AlignItems(ui.Center).
		Background(palette.surface).
		Border(1, palette.okBorder).
		Radius(9).
		Children(func() {
			breathingDot(c, "pop-dot-"+item.Key, palette.ok, true)
			agentBadge(c, item.Agent, item.Label, true)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, item.Label).
					FontSize(12).FontWeight(600).TextColor(palette.ink).SingleLine().Ellipsis("…")
				proj := item.Project
				if proj == "" || proj == "unknown" {
					proj = "工作区任务"
				}
				ui.Text(c, proj).
					FontSize(11).TextColor(palette.secondary).SingleLine().Ellipsis("…")
			})
			ui.Text(c, elapsedLabel(item.StartedAt, now)).
				FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(palette.okText).SingleLine()
			if smallIconButton(c, "pop-dismiss-"+item.Key, icClose, "从运行中移除", false) {
				p.State.dismissRunning(item.Key)
			}
		})
}

func (p *PopoverView) renderFinishedCard(c *ui.Context, ev Event, now time.Time) {
	name := label(ev)
	ui.Column(c).
		Key("pop-fin-"+ev.ID).
		FillWidth().
		Padding(9, 11).
		Gap(6).
		Background(palette.surface).
		Border(1, palette.border).
		Radius(9).
		Children(func() {
			// Card top row: Agent badge + Name + Project + State (if non-normal) + Relative time
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
				agentBadge(c, ev.Agent, name, true)
				ui.Text(c, name).
					FontSize(12).FontWeight(600).TextColor(palette.ink).SingleLine()
				if ev.Project != "" && ev.Project != "unknown" {
					ui.Box(c).
						MaxWidth(118).
						Padding(1.5, 6).
						Radius(5).
						Background(palette.subtleBg).
						Border(1, palette.borderSoft).
						Children(func() {
							ui.Text(c, ev.Project).
								FontSize(10.5).TextColor(palette.secondary).SingleLine().Ellipsis("…")
						})
				}
				if ev.State == "error" || ev.State == "blocked" || ev.Kind == "manual" {
					stLabel, bg, bd, fg := eventStateColors(ev)
					subtleTag(c, stLabel, bg, bd, fg)
				}
				ui.Spacer(c)
				ui.Text(c, relativeTimeLabel(ev.TS, now)).
					FontSize(10.5).FontFeatures("tnum").TextColor(palette.muted).SingleLine()
			})

			// Card body row: Concise 2-line summary + one-click Replay button
			ui.Row(c).FillWidth().AlignItems(ui.End).Gap(8).Children(func() {
				ui.Text(c, previewSummaryText(ev)).
					Grow(1).MinWidth(0).
					FontSize(11.5).
					LineHeight(1.45).
					TextColor(palette.secondary).
					MaxLines(2)
				if replayPillButton(c, "pop-replay-"+ev.ID) {
					p.State.replayEvent(ev)
				}
			})
		})
}
