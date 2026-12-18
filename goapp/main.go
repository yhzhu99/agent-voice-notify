package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed resources/icon.png
var iconPNG []byte

//go:embed web/index.html
var webIndex []byte

type appState struct {
	mu              sync.RWMutex
	cfg             Config
	store           *Store
	tts             *TTS
	announcer       *Announcer
	tracker         *ActivityTracker
	daemon          *Daemon
	logger          *log.Logger
	win             *mygo.Window
	popover         *mygo.Window
	popoverClosing  bool
	tray            *mygo.Tray
	quitting        atomic.Bool
	openAtLogin     atomic.Bool
	installingHooks atomic.Bool

	// UI state protected by mu
	tab             string
	lastNonZeroVol  float64
	showAPIKey      bool
	draftTestText   string
	draftBaseURL    string
	draftModel      string
	draftAPIKey     string
	draftQuietStart string
	draftQuietEnd   string
	toastText       string
	toastBad        bool
	toastUntil      time.Time
	hooksCache      []HookStatus
	lastTrayMuted   int // -1 unset, 0 active, 1 muted
	lastTrayTip     string

	// Debounced config persistence
	saveMu    sync.Mutex
	saveTimer *time.Timer
	saveDirty bool

	// Live refresh loop active only while Popover or Main Window is open
	tickerMu   sync.Mutex
	tickerStop chan struct{}
}

func indexOf(values []string, value string) int {
	for i, v := range values {
		if v == value {
			return i
		}
	}
	return 0
}

func newAppState() *appState {
	cfg := loadConfig()
	_ = ensureDataDir()
	logFile, _ := os.OpenFile(filepath.Join(dataDir(), "log", "daemon.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	logger := log.New(os.Stderr, "", log.LstdFlags)
	if logFile != nil {
		logger = log.New(logFile, "", log.LstdFlags)
	}
	lastVol := cfg.Volume
	if lastVol <= 0 {
		lastVol = 70
	}
	a := &appState{
		cfg:             cfg,
		store:           NewStore(),
		logger:          logger,
		tab:             "notify",
		lastNonZeroVol:  lastVol,
		draftBaseURL:    cfg.Summary.BaseURL,
		draftModel:      cfg.Summary.Model,
		draftAPIKey:     cfg.Summary.APIKey,
		draftQuietStart: cfg.QuietHours.Start,
		draftQuietEnd:   cfg.QuietHours.End,
		lastTrayMuted:   -1,
	}
	a.tts = NewTTS(a.getConfig, a.logger)
	a.tts.onStatus = a.onDataChanged
	a.announcer = NewAnnouncer(a.getConfig, a.store, a.tts, a.onStored, a.logger)
	a.tracker = NewActivityTracker(func() map[string]string {
		return a.getConfig().ProjectAliases
	}, a.onDataChanged)
	return a
}

func (a *appState) getConfig() Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

func shouldSilenceAudio(cfg Config) bool {
	return !cfg.Enabled || paused(cfg) || math.Round(cfg.Volume) <= 0
}

func (a *appState) stopSpeech() {
	if a.announcer != nil {
		a.announcer.ClearPending()
	}
	if a.tts != nil {
		a.tts.Stop()
	}
}

func (a *appState) setConfig(cfg Config) {
	a.mu.Lock()
	a.cfg = cfg
	if cfg.Volume > 0 {
		a.lastNonZeroVol = cfg.Volume
	}
	a.draftBaseURL = cfg.Summary.BaseURL
	a.draftModel = cfg.Summary.Model
	a.draftAPIKey = cfg.Summary.APIKey
	a.draftQuietStart = cfg.QuietHours.Start
	a.draftQuietEnd = cfg.QuietHours.End
	a.mu.Unlock()
	if shouldSilenceAudio(cfg) {
		a.stopSpeech()
	}
	a.updateTrayAppearance()
	a.invalidateAll()
}

func (a *appState) updateConfig(mutate func(*Config), debounce bool, toast string) {
	a.mu.Lock()
	cfg := a.cfg
	mutate(&cfg)
	a.cfg = cfg
	if cfg.Volume > 0 {
		a.lastNonZeroVol = cfg.Volume
	}
	a.mu.Unlock()

	if shouldSilenceAudio(cfg) {
		a.stopSpeech()
	}
	if debounce {
		a.scheduleSave()
	} else {
		a.saveNow()
	}
	if toast != "" {
		a.setToast(toast, false)
	}
	a.updateTrayAppearance()
	a.invalidateAll()
}

func (a *appState) scheduleSave() {
	a.saveMu.Lock()
	a.saveDirty = true
	if a.saveTimer != nil {
		a.saveTimer.Stop()
	}
	a.saveTimer = time.AfterFunc(220*time.Millisecond, func() {
		a.flushSave()
	})
	a.saveMu.Unlock()
}

func (a *appState) saveNow() {
	a.saveMu.Lock()
	if a.saveTimer != nil {
		a.saveTimer.Stop()
		a.saveTimer = nil
	}
	a.saveDirty = false
	a.saveMu.Unlock()
	if err := saveConfig(a.getConfig()); err != nil && a.logger != nil {
		a.logger.Printf("save config: %v", err)
	}
}

func (a *appState) flushSave() {
	a.saveMu.Lock()
	if !a.saveDirty {
		a.saveMu.Unlock()
		return
	}
	a.saveDirty = false
	a.saveTimer = nil
	a.saveMu.Unlock()
	if err := saveConfig(a.getConfig()); err != nil && a.logger != nil {
		a.logger.Printf("save config: %v", err)
	}
}

func (a *appState) setEnabled(on bool) {
	msg := "已关闭语音通知"
	if on {
		msg = "已启用语音通知"
	}
	a.updateConfig(func(c *Config) { c.Enabled = on }, false, msg)
}

func (a *appState) setVolume(v float64) {
	v = math.Max(0, math.Min(100, math.Round(v)))
	a.updateConfig(func(c *Config) { c.Volume = v }, true, "")
}

func (a *appState) toggleMute() {
	a.mu.RLock()
	cur := a.cfg.Volume
	restore := a.lastNonZeroVol
	a.mu.RUnlock()
	if restore <= 0 {
		restore = 70
	}
	if math.Round(cur) <= 0 {
		a.updateConfig(func(c *Config) { c.Volume = restore }, false, "已取消静音")
	} else {
		a.updateConfig(func(c *Config) { c.Volume = 0 }, false, "已静音")
	}
}

func (a *appState) setRate(rate float64) {
	rate = math.Max(-5, math.Min(10, math.Round(rate*10)/10))
	a.updateConfig(func(c *Config) { c.Rate = rate }, true, "")
}

func (a *appState) setEngine(engine string) {
	a.updateConfig(func(c *Config) { c.Engine = engine }, false, "已保存")
}

func (a *appState) setVerbosity(v string) {
	a.updateConfig(func(c *Config) { c.Verbosity = v }, false, "已保存")
}

func (a *appState) setTrigger(v string) {
	a.updateConfig(func(c *Config) { c.Trigger = v }, false, "已保存")
}

func (a *appState) setMinDuration(sec float64) {
	a.updateConfig(func(c *Config) { c.MinDurationSec = sec }, true, "")
}

func (a *appState) setNotifyFlags(completed, blocked, errFlag bool) {
	a.updateConfig(func(c *Config) {
		c.Notify.Completed = completed
		c.Notify.Blocked = blocked
		c.Notify.Error = errFlag
	}, false, "已保存")
}

func (a *appState) setQuietHours(enabled bool, start, end string) {
	a.mu.Lock()
	a.draftQuietStart = start
	a.draftQuietEnd = end
	a.mu.Unlock()
	a.updateConfig(func(c *Config) {
		c.QuietHours.Enabled = enabled
		if strings.TrimSpace(start) != "" {
			c.QuietHours.Start = strings.TrimSpace(start)
		}
		if strings.TrimSpace(end) != "" {
			c.QuietHours.End = strings.TrimSpace(end)
		}
	}, true, "")
}

func (a *appState) setSummaryMode(mode string) {
	msg := "已切换至智能摘要"
	if mode == "local" {
		msg = "已切换至本地截取"
	}
	a.updateConfig(func(c *Config) { c.Summary.Mode = mode }, false, msg)
}

func (a *appState) setSummaryFields(baseURL, model, apiKey string) {
	a.mu.Lock()
	a.draftBaseURL = baseURL
	a.draftModel = model
	a.draftAPIKey = apiKey
	a.mu.Unlock()
	a.updateConfig(func(c *Config) {
		c.Summary.BaseURL = strings.TrimSpace(baseURL)
		c.Summary.Model = strings.TrimSpace(model)
		c.Summary.APIKey = strings.TrimSpace(apiKey)
	}, true, "")
}

func (a *appState) getDraftSummary() (baseURL, model, apiKey string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.draftBaseURL, a.draftModel, a.draftAPIKey
}

func (a *appState) getDraftQuietHours() (start, end string) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.draftQuietStart, a.draftQuietEnd
}

func (a *appState) getDraftTestText() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.draftTestText
}

func (a *appState) setDraftTestText(s string) {
	a.mu.Lock()
	a.draftTestText = s
	a.mu.Unlock()
}

func (a *appState) isAPIKeyVisible() bool {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.showAPIKey
}

func (a *appState) toggleAPIKeyVisible() {
	a.mu.Lock()
	a.showAPIKey = !a.showAPIKey
	a.mu.Unlock()
	a.invalidateAll()
}

func (a *appState) activeTab() string {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.tab
}

func (a *appState) setActiveTab(tab string) {
	a.mu.Lock()
	a.tab = tab
	a.mu.Unlock()
	if tab == "hooks" {
		go a.refreshHooksCache()
	}
	a.invalidateAll()
}

func (a *appState) setToast(msg string, bad bool) {
	a.mu.Lock()
	a.toastText = msg
	a.toastBad = bad
	a.toastUntil = time.Now().Add(2200 * time.Millisecond)
	a.mu.Unlock()
	a.invalidateAll()
}

func (a *appState) currentToast(now time.Time) (string, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.toastText == "" || now.After(a.toastUntil) {
		return "", false
	}
	return a.toastText, a.toastBad
}

func (a *appState) isOpenAtLogin() bool {
	return a.openAtLogin.Load()
}

func (a *appState) syncOpenAtLogin() {
	go func() {
		v := queryOpenAtLogin()
		if prev := a.openAtLogin.Swap(v); prev != v {
			a.invalidateAll()
		}
	}()
}

func (a *appState) setOpenAtLogin(on bool) {
	go func() {
		if err := applyOpenAtLogin(on); err != nil {
			if a.logger != nil {
				a.logger.Printf("set open at login: %v", err)
			}
			a.openAtLogin.Store(queryOpenAtLogin())
			a.setToast(truncate(err.Error(), 40), true)
			return
		}
		a.openAtLogin.Store(queryOpenAtLogin())
		if on {
			a.setToast("已开启开机自启", false)
		} else {
			a.setToast("已关闭开机自启", false)
		}
	}()
}

func (a *appState) isInstallingHooks() bool {
	return a.installingHooks.Load()
}

func (a *appState) hooksSnapshot() []HookStatus {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make([]HookStatus, len(a.hooksCache))
	copy(out, a.hooksCache)
	return out
}

func (a *appState) refreshHooksCache() {
	statuses := HookStatuses()
	a.mu.Lock()
	a.hooksCache = statuses
	a.mu.Unlock()
	a.invalidateAll()
}

func (a *appState) installHooksAsync() {
	if !a.installingHooks.CompareAndSwap(false, true) {
		return
	}
	a.invalidateAll()
	go func() {
		defer a.installingHooks.Store(false)
		statuses := InstallHooks()
		a.mu.Lock()
		a.hooksCache = statuses
		a.mu.Unlock()
		a.setToast("Hooks 已安装并同步", false)
	}()
}

func (a *appState) runningSnapshot() []RunningAgent {
	if a.tracker == nil {
		return nil
	}
	return a.tracker.Running()
}

func (a *appState) recentEvents(limit int) []Event {
	if a.store == nil {
		return nil
	}
	return a.store.Recent(limit)
}

func (a *appState) dismissRunning(key string) {
	if a.tracker != nil {
		a.tracker.Dismiss(key)
	}
	a.updateTrayAppearance()
	a.invalidateAll()
}

func (a *appState) replayEvent(ev Event) {
	text := strings.TrimSpace(ev.Text)
	if text == "" {
		text = strings.TrimSpace(ev.Message)
	}
	if text == "" {
		return
	}
	a.tts.Enqueue(text)
	a.setToast("已加入重播队列", false)
}

func (a *appState) testSpeech() {
	text := strings.TrimSpace(a.getDraftTestText())
	if text == "" {
		text = "语音通知测试，音量、语速和播报方式都可以在面板里调整。"
	}
	a.tts.Enqueue(text)
	a.setToast("已加入试听队列", false)
}

func (a *appState) refreshAll() {
	a.syncOpenAtLogin()
	go a.refreshHooksCache()
	a.updateTrayAppearance()
	a.invalidateAll()
}

func (a *appState) onStored(Event) {
	a.onDataChanged()
}

func (a *appState) onDataChanged() {
	a.updateTrayAppearance()
	a.invalidateAll()
}

func (a *appState) invalidateAll() {
	if a.quitting.Load() {
		return
	}
	a.mu.RLock()
	win := a.win
	pop := a.popover
	a.mu.RUnlock()
	if win != nil && !win.IsDestroyed() && win.IsVisible() {
		win.Invalidate()
	}
	if pop != nil && !pop.IsDestroyed() {
		pop.Invalidate()
	}
}

func (a *appState) pause(minutes float64) {
	var until int64
	msg := "已恢复语音播报"
	if minutes > 0 {
		until = time.Now().Add(time.Duration(minutes * float64(time.Minute))).UnixMilli()
		msg = fmt.Sprintf("已暂停 %d 分钟", int(minutes))
	}
	a.updateConfig(func(c *Config) { c.PausedUntil = until }, false, msg)
}

func (a *appState) show() {
	a.showTab(a.activeTab())
}

func (a *appState) showTab(tab string) {
	a.closePopover()
	a.mu.Lock()
	if tab != "" {
		a.tab = tab
	}
	a.mu.Unlock()
	a.syncOpenAtLogin()
	win := a.ensureMainWindow()
	win.Show()
	win.Focus()
	go a.refreshHooksCache()
	a.updateLiveTicker()
	win.Invalidate()
}

func (a *appState) ensureMainWindow() *mygo.Window {
	a.mu.RLock()
	if a.win != nil && !a.win.IsDestroyed() {
		win := a.win
		a.mu.RUnlock()
		return win
	}
	a.mu.RUnlock()

	width, height := 880, 648
	if display := mygo.Screen.PrimaryDisplay(); display.Bounds.Width > 0 && display.Bounds.Height > 0 {
		if width > display.Bounds.Width-80 {
			width = max(680, display.Bounds.Width-80)
		}
		if height > display.Bounds.Height-80 {
			height = max(480, display.Bounds.Height-80)
		}
	}

	view := &MainWindowView{State: a}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title:     "Agent Voice Notify",
		Width:     width,
		Height:    height,
		MinWidth:  680,
		MinHeight: 480,
		Hidden:    true,
		Content:   ui.View(view.View),
	})
	win.OnClosed(func() {
		a.mu.Lock()
		if a.win == win {
			a.win = nil
		}
		a.mu.Unlock()
		a.updateLiveTicker()
	})
	a.mu.Lock()
	if a.win != nil && !a.win.IsDestroyed() {
		existing := a.win
		a.mu.Unlock()
		win.Destroy()
		return existing
	}
	a.win = win
	a.mu.Unlock()
	return win
}

func (a *appState) closePopover() {
	a.mu.Lock()
	pop := a.popover
	if pop != nil {
		a.popoverClosing = true
	}
	a.mu.Unlock()
	if pop != nil {
		pop.Close()
	}
}

func (a *appState) togglePopover() {
	a.mu.Lock()
	pop := a.popover
	closing := a.popoverClosing
	if pop != nil && !closing {
		a.popoverClosing = true
	}
	a.mu.Unlock()
	if pop != nil {
		if !closing {
			pop.Close()
		}
		return
	}
	if closing {
		return
	}

	a.syncOpenAtLogin()
	view := &PopoverView{State: a}
	pop = mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:      a.tray,
		Placement: mygo.PlacementBottom,
		Gap:       6,
		Width:     376,
		Height:    548,
		Focusable: true,
		Shadow:    true,
		Popover:   true,
		Content:   ui.View(view.View),
	})
	a.mu.Lock()
	a.popover = pop
	a.popoverClosing = false
	a.mu.Unlock()
	pop.OnClosed(func() {
		a.mu.Lock()
		if a.popover == pop {
			a.popover = nil
			a.popoverClosing = false
		}
		a.mu.Unlock()
		a.updateLiveTicker()
	})
	a.updateLiveTicker()
	pop.Invalidate()
}

// updateLiveTicker runs a lightweight 1-second refresh loop strictly while the
// Popover or Main Window is open, stopping immediately when both close (0% idle CPU).
func (a *appState) updateLiveTicker() {
	a.mu.RLock()
	visible := !a.quitting.Load() && ((a.popover != nil && !a.popover.IsDestroyed()) || (a.win != nil && !a.win.IsDestroyed() && a.win.IsVisible()))
	a.mu.RUnlock()

	a.tickerMu.Lock()
	defer a.tickerMu.Unlock()
	if visible {
		if a.tickerStop != nil {
			return
		}
		stop := make(chan struct{})
		a.tickerStop = stop
		go func() {
			ticker := time.NewTicker(1 * time.Second)
			defer ticker.Stop()
			lastKey := ""
			for {
				select {
				case <-stop:
					return
				case now := <-ticker.C:
					running := a.runningSnapshot()
					cfg := a.getConfig()
					toast, _ := a.currentToast(now)
					a.updateTrayAppearance()

					var key string
					if len(running) > 0 {
						// Tick every second so live elapsed durations stay accurate.
						key = fmt.Sprintf("run:%d:%d:%t:%s", len(running), now.Unix(), paused(cfg), toast)
					} else {
						// Idle: only redraw when pause/toast changes or every 30s for relative timestamps.
						key = fmt.Sprintf("idle:%d:%t:%s", now.Unix()/30, paused(cfg), toast)
					}
					if key != lastKey {
						lastKey = key
						a.invalidateAll()
					}
				}
			}
		}()
		return
	}
	if a.tickerStop != nil {
		close(a.tickerStop)
		a.tickerStop = nil
	}
}

func (a *appState) updateTrayAppearance() {
	if a.quitting.Load() {
		return
	}
	a.mu.RLock()
	tray := a.tray
	cfg := a.cfg
	lastMuted := a.lastTrayMuted
	lastTip := a.lastTrayTip
	a.mu.RUnlock()
	if tray == nil {
		return
	}
	isPaused := paused(cfg)
	muted := !cfg.Enabled || isPaused || math.Round(cfg.Volume) <= 0
	mutedVal := 0
	if muted {
		mutedVal = 1
	}

	tip := "Agent Voice Notify · 监听中"
	if !cfg.Enabled {
		tip = "Agent Voice Notify · 已关闭"
	} else if isPaused {
		tip = "Agent Voice Notify · 暂停至 " + time.UnixMilli(cfg.PausedUntil).Format("15:04")
	} else if math.Round(cfg.Volume) <= 0 {
		tip = "Agent Voice Notify · 已静音"
	}
	if running := a.runningSnapshot(); len(running) > 0 {
		tip += fmt.Sprintf(" · %d 个运行中", len(running))
	}

	if runtime.GOOS == "darwin" && mutedVal != lastMuted {
		_ = tray.SetIcon(trayTemplateIcon(muted), true)
	}
	if tip != lastTip {
		tray.SetToolTip(tip)
	}
	a.mu.Lock()
	a.lastTrayMuted = mutedVal
	a.lastTrayTip = tip
	a.mu.Unlock()
}

func (a *appState) buildContextMenu() *mygo.Menu {
	cfg := a.getConfig()
	isPaused := paused(cfg)
	pauseItem := &mygo.MenuItem{
		Label: "暂停 30 分钟",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.pause(30) },
	}
	if isPaused {
		pauseItem = &mygo.MenuItem{
			Label: "立即恢复播报",
			Click: func(*mygo.MenuItem, *mygo.Window) { a.pause(0) },
		}
	}
	toggleLabel := "关闭语音播报"
	if !cfg.Enabled {
		toggleLabel = "启用语音播报"
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "打开完整设置", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		mygo.Separator(),
		{Label: toggleLabel, Click: func(*mygo.MenuItem, *mygo.Window) { a.setEnabled(!cfg.Enabled) }},
		pauseItem,
		mygo.Separator(),
		{Label: "退出 Agent Voice Notify", Click: func(*mygo.MenuItem, *mygo.Window) { a.quit() }},
	})
}

func (a *appState) quit() {
	mygo.App.Quit()
}

func (a *appState) createTray() {
	cfg := a.getConfig()
	muted := !cfg.Enabled || paused(cfg) || math.Round(cfg.Volume) <= 0
	opts := mygo.TrayOptions{
		ID:             "agent-voice-notify",
		Icon:           iconPNG,
		IconIsTemplate: false,
		ToolTip:        "Agent Voice Notify",
	}
	if runtime.GOOS == "darwin" {
		opts.Icon = trayTemplateIcon(muted)
		opts.IconIsTemplate = true
	}
	tray, err := mygo.NewTray(opts)
	if err != nil {
		if a.logger != nil {
			a.logger.Printf("create tray: %v", err)
		}
		return
	}
	a.mu.Lock()
	a.tray = tray
	if muted {
		a.lastTrayMuted = 1
	} else {
		a.lastTrayMuted = 0
	}
	a.mu.Unlock()

	tray.OnClick(a.togglePopover)
	tray.OnRightClick(func() {
		a.closePopover()
		menu := a.buildContextMenu()
		tray.SetMenu(menu)
		defer tray.SetMenu(nil)
		tray.PopUpMenu()
	})
	a.updateTrayAppearance()
}

func (a *appState) start() {
	a.tts.Start()
	a.daemon = NewDaemon(
		a.getConfig,
		a.setConfig,
		a.store,
		a.tts,
		a.announcer,
		a.show,
		func() { mygo.App.Quit() },
		a.logger,
	)
	a.daemon.SetTracker(a.tracker)
	a.daemon.SetOpenAtLoginFn(a.isOpenAtLogin)
	if err := a.daemon.Start(); err != nil {
		// Another instance owns the port; ask it to show its settings window.
		client := http.Client{Timeout: 1500 * time.Millisecond}
		_, _ = client.Post("http://127.0.0.1:38472/api/show", "application/json", strings.NewReader("{}"))
		mygo.App.Quit()
		return
	}

	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	if runtime.GOOS == "windows" {
		cmd := exec.Command("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "AgentVoiceNotify", "/f")
		hideWindow(cmd)
		_ = cmd.Run()
		if !mygo.App.OpenAtLogin() {
			_ = mygo.App.SetOpenAtLogin(true)
		}
	}
	a.syncOpenAtLogin()

	// Install/repair hooks asynchronously so startup and tray appearance are instantaneous.
	// Every installer is byte-for-byte idempotent (never touches unchanged files or Codex trust).
	go func() {
		statuses := InstallHooks()
		a.mu.Lock()
		a.hooksCache = statuses
		a.mu.Unlock()
		a.invalidateAll()
	}()

	a.createTray()

	if !mygo.App.WasOpenedAtLogin() {
		a.show()
	}
}

func runApp() {
	mygo.App.SetName("Agent Voice Notify")
	mygo.App.OnWindowAllClosed(func() {})
	if runtime.GOOS == "darwin" {
		mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
			{Role: mygo.RoleAppMenu},
			{Role: mygo.RoleEditMenu},
			{Role: mygo.RoleWindowMenu},
		}))
	}
	state := newAppState()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		state.quitting.Store(true)
		state.stopSpeech()
		state.flushSave()
		state.updateLiveTicker()
		if state.daemon != nil {
			state.daemon.Stop()
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		state.mu.RLock()
		pop := state.popover
		win := state.win
		tray := state.tray
		state.mu.RUnlock()
		if pop != nil && !pop.IsDestroyed() {
			pop.Close()
		}
		if win != nil && !win.IsDestroyed() {
			win.Destroy()
		}
		if tray != nil {
			tray.Destroy()
		}
	})
	mygo.App.WhenReady(state.start)
	if err := mygo.App.Run(); err != nil {
		state.logger.Fatal(err)
	}
}

func hookLog(message string) {
	_ = ensureDataDir()
	f, err := os.OpenFile(filepath.Join(dataDir(), "log", "hook.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format(time.RFC3339), message)
}

func isFastLifecycleEvent(event string) bool {
	name := strings.ToLower(strings.NewReplacer("_", "", "-", "", ".", "", " ", "").Replace(event))
	switch name {
	case "preinvocation", "userpromptsubmit", "userpromptsubmitted", "beforeagent", "beforeagentstart",
		"agentstart", "turnstart", "turnendsilent", "agentend", "sessionend", "sessionshutdown":
		return true
	}
	return false
}

func runHook(args []string) {
	agent := "unknown"
	base := "http://127.0.0.1:38472"
	event := ""
	distro := ""
	cwd := ""
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--agent":
			if i+1 < len(args) {
				agent = args[i+1]
				i++
			}
		case "--url":
			if i+1 < len(args) {
				base = strings.TrimRight(args[i+1], "/")
				i++
			}
		case "--event":
			if i+1 < len(args) {
				event = args[i+1]
				i++
			}
		case "--distro":
			if i+1 < len(args) {
				distro = args[i+1]
				i++
			}
		case "--cwd":
			if i+1 < len(args) {
				cwd = args[i+1]
				i++
			}
		}
	}
	data, _ := io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
	if len(strings.TrimSpace(string(data))) == 0 {
		for _, arg := range args {
			arg = strings.TrimSpace(arg)
			if strings.HasPrefix(arg, "{") && json.Valid([]byte(arg)) {
				data = []byte(arg)
				break
			}
		}
	}
	payload := map[string]any{}
	if len(strings.TrimSpace(string(data))) > 0 {
		if json.Unmarshal(data, &payload) != nil {
			payload = map[string]any{"message": string(data), "hook_event_name": event}
		}
	}
	meta := payload
	if nested, ok := payload["payload"].(map[string]any); ok {
		meta = nested
	}
	if agent == "" || agent == "auto" || agent == "magpie" {
		if detected := firstString(meta, "agent", "agent_name", "agentName", "harness", "source", "cli"); detected != "" {
			agent = detected
		}
	}
	if agent == "" || agent == "auto" {
		agent = "magpie"
	}
	if agent == "unknown" {
		hookLog("unknown hook args: " + strings.Join(args, " "))
	}
	if !isFastLifecycleEvent(event) && agent == "codex" && firstString(meta, "last-assistant-message", "last_assistant_message", "lastAssistantMessage") == "" {
		hookLog("codex notify payload: " + truncate(string(data), 2000))
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	body, _ := json.Marshal(map[string]any{
		"payload": payload,
		"cwd":     cwd,
		"distro":  distro,
		"event":   event,
	})
	query := url.Values{"agent": []string{agent}}
	if distro != "" {
		query.Set("distro", distro)
	}
	if event != "" {
		query.Set("event", event)
	}
	timeout := 1500 * time.Millisecond
	if isFastLifecycleEvent(event) {
		timeout = 400 * time.Millisecond
	}
	client := http.Client{Timeout: timeout}
	response, err := client.Post(base+"/api/event?"+query.Encode(), "application/json", strings.NewReader(string(body)))
	if err != nil {
		if !isFastLifecycleEvent(event) {
			hookLog(agent + " " + err.Error())
		}
	} else {
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
	}
	fmt.Println("{}")
}

func runStatus() {
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://127.0.0.1:38472/api/status")
	if err != nil {
		fmt.Println("daemon unreachable:", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(os.Stdout, resp.Body)
	fmt.Println()
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook":
			runHook(os.Args[2:])
			return
		case "install":
			for _, hook := range InstallHooks() {
				state := "未安装"
				if hook.Installed {
					state = "已安装"
				}
				fmt.Printf("%-12s %s  %s\n", hook.Label, state, hook.Note)
			}
			return
		case "uninstall":
			UninstallHooks()
			fmt.Println("hooks removed")
			return
		case "status":
			runStatus()
			return
		case "test":
			client := http.Client{Timeout: 2 * time.Second}
			_, err := client.Post("http://127.0.0.1:38472/api/test", "application/json", strings.NewReader("{}"))
			if err != nil {
				fmt.Println(err)
			}
			return
		}
	}
	runApp()
}
