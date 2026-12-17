package main

import (
	"bytes"
	"image/png"
	"io"
	"log"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func newTestAppState(t *testing.T) *appState {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := defaultConfig()
	logger := log.New(io.Discard, "", 0)
	a := &appState{
		cfg:             cfg,
		store:           NewStore(),
		logger:          logger,
		tab:             "notify",
		lastNonZeroVol:  cfg.Volume,
		draftBaseURL:    cfg.Summary.BaseURL,
		draftModel:      cfg.Summary.Model,
		draftAPIKey:     cfg.Summary.APIKey,
		draftQuietStart: cfg.QuietHours.Start,
		draftQuietEnd:   cfg.QuietHours.End,
		lastTrayMuted:   -1,
		hooksCache: []HookStatus{
			{Agent: "codex", Label: "Codex", File: "~/.codex/hooks.json", Installed: true, LiveMode: "结束 Hook + 实时探测"},
			{Agent: "claude", Label: "Claude", File: "~/.claude/settings.json", Installed: true, LiveMode: "启停 Hook"},
			{Agent: "agy", Label: "Antigravity", File: "~/.gemini/config/hooks.json", Installed: true, LiveMode: "启停 Hook"},
		},
	}
	a.tts = NewTTS(a.getConfig, logger)
	a.announcer = NewAnnouncer(a.getConfig, a.store, a.tts, nil, logger)
	a.tracker = NewActivityTracker(nil, nil)
	a.tracker.codexHomeFn = func() string { return "" }
	return a
}

func TestPopoverViewRendersAndInteracts(t *testing.T) {
	s := newTestAppState(t)
	s.tracker.MarkStarted("agy", "", "conv-pop-1", "agent-voice-notify", "/tmp/agent-voice-notify", "", 0)
	s.store.Add(Event{
		TS:      time.Now().Add(-2 * time.Minute).UnixMilli(),
		Agent:   "claude",
		Project: "KeyPulse",
		State:   "completed",
		Text:    "Claude，完成。已优化菜单栏弹出面板渲染性能。",
	})

	pop := &PopoverView{State: s}
	tt := ui.NewTester(pop.View, 376, 548)

	for _, want := range []string{
		"Agent Voice Notify",
		"监听播报中",
		"智能摘要",
		"本地截取",
		"暂停 30 分钟",
		"开机自启",
		"运行中",
		"Antigravity",
		"agent-voice-notify",
		"刚结束",
		"Claude",
		"KeyPulse",
		"已优化菜单栏弹出面板渲染性能。",
		"重播",
		"打开完整设置",
		"退出",
	} {
		if !tt.HasText(want) {
			t.Fatalf("popover missing expected text %q; got %v", want, tt.Texts())
		}
	}
	if tt.HasText("试听") {
		t.Fatalf("popover must not include 试听 button; got %v", tt.Texts())
	}

	// Footer actions must never clip outside popover bounds.
	for _, label := range []string{"打开完整设置", "退出"} {
		r, ok := tt.Find(label)
		if !ok || r.Y+r.H > 548 || r.X+r.W > 376 {
			t.Fatalf("popover footer %q clipped: %+v", label, r)
		}
	}

	// Click summary mode segment "本地截取" and verify config updates.
	if err := tt.Click("本地截取"); err != nil {
		t.Fatalf("click 本地截取: %v", err)
	}
	if got := s.getConfig().Summary.Mode; got != "local" {
		t.Fatalf("expected summary mode 'local' after click, got %q", got)
	}

	// Click "暂停 30 分钟" and verify paused state reflects immediately.
	if err := tt.Click("暂停 30 分钟"); err != nil {
		t.Fatalf("click 暂停 30 分钟: %v", err)
	}
	if !paused(s.getConfig()) {
		t.Fatalf("expected paused after clicking 暂停 30 分钟")
	}
	if !tt.HasText("立即恢复播报") {
		t.Fatalf("expected 立即恢复播报 button after pausing")
	}

	// Click "重播" and verify the event text is enqueued on TTS.
	if err := tt.Click("重播"); err != nil {
		t.Fatalf("click 重播: %v", err)
	}
	select {
	case spoken := <-s.tts.queue:
		if spoken != "Claude，完成。已优化菜单栏弹出面板渲染性能。" {
			t.Fatalf("unexpected replayed text: %q", spoken)
		}
	default:
		t.Fatalf("expected replay click to enqueue speech")
	}
}

func TestMainWindowViewAllTabsAndSizes(t *testing.T) {
	s := newTestAppState(t)
	s.tracker.MarkStarted("codex", "", "sess-mw", "workstation", "/tmp/workstation", "", 0)
	s.store.Add(Event{
		TS:         time.Now().Add(-30 * time.Second).UnixMilli(),
		Agent:      "agy",
		Project:    "agent-voice-notify",
		State:      "completed",
		Text:       "Antigravity，完成。已完成主窗口视觉重构。",
		DurationMs: 42000,
	})

	mw := &MainWindowView{State: s}
	for _, sz := range [][2]int{{880, 648}, {680, 480}, {1120, 740}} {
		tt := ui.NewTester(mw.View, sz[0], sz[1])

		// Default tab: notify
		for _, want := range []string{"Agent Voice Notify", "通知与语音", "启用语音通知", "播报音量", "播报语速", "语音试听"} {
			if !tt.HasText(want) {
				t.Fatalf("%dx%d notify tab missing %q", sz[0], sz[1], want)
			}
		}

		// Switch to summary tab
		if err := tt.Click("播报与摘要"); err != nil {
			t.Fatalf("%dx%d click 播报与摘要: %v", sz[0], sz[1], err)
		}
		for _, want := range []string{"播报详略", "触发时机", "智能摘要", "接口地址", "摘要模型", "API Key"} {
			if !tt.HasText(want) {
				t.Fatalf("%dx%d summary tab missing %q; texts=%v", sz[0], sz[1], want, tt.Texts())
			}
		}

		// Switch to hooks tab
		if err := tt.Click("Hooks 集成"); err != nil {
			t.Fatalf("%dx%d click Hooks 集成: %v", sz[0], sz[1], err)
		}
		for _, want := range []string{"Codex", "Claude", "Antigravity", "安装 / 修复 Hooks"} {
			if !tt.HasText(want) {
				t.Fatalf("%dx%d hooks tab missing %q", sz[0], sz[1], want)
			}
		}

		// Switch to activity tab
		if err := tt.Click("实时与记录"); err != nil {
			t.Fatalf("%dx%d click 实时与记录: %v", sz[0], sz[1], err)
		}
		for _, want := range []string{"运行中的 Agent", "Codex", "最近播报", "重播"} {
			if !tt.HasText(want) {
				t.Fatalf("%dx%d activity tab missing %q", sz[0], sz[1], want)
			}
		}

		// Return to notify tab for next size pass
		if err := tt.Click("通知与语音"); err != nil {
			t.Fatalf("%dx%d click 通知与语音: %v", sz[0], sz[1], err)
		}
	}
}

func TestTrayTemplateIconsAndFormatHelpers(t *testing.T) {
	for _, muted := range []bool{false, true} {
		data := trayTemplateIcon(muted)
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("trayTemplateIcon(muted=%v) invalid png: %v", muted, err)
		}
		if b := img.Bounds(); b.Dx() != 32 || b.Dy() != 32 {
			t.Fatalf("trayTemplateIcon(muted=%v) size=%dx%d, want 32x32", muted, b.Dx(), b.Dy())
		}
	}

	now := time.Date(2026, 12, 17, 20, 30, 0, 0, time.Local)
	if got := relativeTimeLabel(now.Add(-15*time.Second).UnixMilli(), now); got != "刚刚" {
		t.Fatalf("relativeTimeLabel 15s = %q, want 刚刚", got)
	}
	if got := relativeTimeLabel(now.Add(-3*time.Minute).UnixMilli(), now); got != "3 分钟前" {
		t.Fatalf("relativeTimeLabel 3m = %q, want 3 分钟前", got)
	}
	if got := elapsedLabel(now.Add(-95*time.Second).UnixMilli(), now); got != "01:35" {
		t.Fatalf("elapsedLabel 95s = %q, want 01:35", got)
	}
	ev := Event{Text: "Antigravity，完成。已更新菜单栏交互。"}
	if got := previewSummaryText(ev); got != "已更新菜单栏交互。" {
		t.Fatalf("previewSummaryText = %q", got)
	}
}
