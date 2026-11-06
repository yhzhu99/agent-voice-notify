package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

//go:embed resources/icon.png
var iconPNG []byte

type uiSettings struct {
	enabled      bool
	volume       float64
	rate         float64
	verbosity    string
	trigger      string
	summaryMode  string
	summaryModel string
	summaryKey   string
	testText     string
}

type appState struct {
	mu           sync.Mutex
	cfg          Config
	store        *Store
	tts          *TTS
	announcer    *Announcer
	daemon       *Daemon
	win          *mygo.Window
	tray         *mygo.Tray
	hooks        []HookStatus
	ui           uiSettings
	logger       *log.Logger
	quitting     bool
	contentWidth int
	scale        float64
	viewport     float32
}

var (
	verbosityLabels = []string{"极简 · 只说 agent 和项目", "标准 · 加一句摘要", "详细 · 加本轮耗时"}
	verbosityValues = []string{"minimal", "standard", "detailed"}
	triggerLabels   = []string{"每轮结束", "仅长任务", "仅完成 / 阻塞 / 出错"}
	triggerValues   = []string{"every_turn", "long_task", "completion_only"}
	summaryLabels   = []string{"DeepSeek 短摘要", "本地截取"}
	summaryValues   = []string{"deepseek", "local"}
)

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
	a := &appState{
		cfg:          cfg,
		store:        NewStore(),
		logger:       logger,
		contentWidth: 760,
		scale:        1,
	}
	a.ui = uiSettings{
		enabled:      cfg.Enabled,
		volume:       cfg.Volume,
		rate:         cfg.Rate,
		verbosity:    verbosityLabels[indexOf(verbosityValues, cfg.Verbosity)],
		trigger:      triggerLabels[indexOf(triggerValues, cfg.Trigger)],
		summaryMode:  summaryLabels[indexOf(summaryValues, cfg.Summary.Mode)],
		summaryModel: cfg.Summary.Model,
		summaryKey:   cfg.Summary.APIKey,
	}
	a.tts = NewTTS(a.getConfig, a.logger)
	a.announcer = NewAnnouncer(a.getConfig, a.store, a.tts, a.onStored, a.logger)
	return a
}

func (a *appState) getConfig() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *appState) setConfig(cfg Config) {
	a.mu.Lock()
	a.cfg = cfg
	ui := a.ui
	a.mu.Unlock()
	ui.enabled = cfg.Enabled
	ui.volume = cfg.Volume
	ui.rate = cfg.Rate
	ui.verbosity = verbosityLabels[indexOf(verbosityValues, cfg.Verbosity)]
	ui.trigger = triggerLabels[indexOf(triggerValues, cfg.Trigger)]
	ui.summaryMode = summaryLabels[indexOf(summaryValues, cfg.Summary.Mode)]
	ui.summaryModel = cfg.Summary.Model
	ui.summaryKey = cfg.Summary.APIKey
	a.ui = ui
	a.invalidate()
}

func (a *appState) onStored(Event) {
	a.invalidate()
}

func (a *appState) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *appState) applyUI() {
	cfg := a.getConfig()
	cfg.Enabled = a.ui.enabled
	cfg.Volume = a.ui.volume
	cfg.Rate = a.ui.rate
	cfg.Verbosity = verbosityValues[indexOf(verbosityLabels, a.ui.verbosity)]
	cfg.Trigger = triggerValues[indexOf(triggerLabels, a.ui.trigger)]
	cfg.Summary.Mode = summaryValues[indexOf(summaryLabels, a.ui.summaryMode)]
	cfg.Summary.Model = strings.TrimSpace(a.ui.summaryModel)
	cfg.Summary.APIKey = strings.TrimSpace(a.ui.summaryKey)
	a.mu.Lock()
	a.cfg = cfg
	a.mu.Unlock()
	if err := saveConfig(cfg); err != nil {
		a.logger.Printf("save config: %v", err)
	}
}

func (a *appState) pause(minutes float64) {
	cfg := a.getConfig()
	if minutes <= 0 {
		cfg.PausedUntil = 0
	} else {
		cfg.PausedUntil = time.Now().Add(time.Duration(minutes * float64(time.Minute))).UnixMilli()
	}
	_ = saveConfig(cfg)
	a.mu.Lock()
	a.cfg = cfg
	a.mu.Unlock()
	a.invalidate()
}

func (a *appState) setHooks(hooks []HookStatus) {
	a.mu.Lock()
	a.hooks = hooks
	a.mu.Unlock()
	a.invalidate()
}

func (a *appState) show() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Focus()
}

func engineLabel(status TTSStatus) string {
	switch status.Engine {
	case "edge":
		return "Edge TTS"
	case "sapi":
		return "系统语音"
	case "say":
		return "say"
	case "":
		return "待机"
	default:
		return status.Engine
	}
}

func engineWarning(status TTSStatus) string {
	if status.Error == "" {
		return ""
	}
	return "Edge TTS 不可用，已回退：" + truncate(status.Error, 90)
}

func timeLabel(ms int64) string {
	return time.UnixMilli(ms).Format("15:04:05")
}

func (a *appState) view(c *ui.Context) {
	a.mu.Lock()
	cfg := a.cfg
	hooks := append([]HookStatus(nil), a.hooks...)
	ttsStatus := a.tts.Status()
	queue := a.tts.QueueLen()
	a.mu.Unlock()
	events := a.store.Recent(20)
	t := c.Theme()

	fieldLabel := func(text string) {
		ui.Text(c, text).FontSize(12).TextColor(t.TextMuted)
	}
	section := func(title string) {
		ui.Text(c, title).FontSize(15).Bold().Padding(0, 8)
	}
	// full gives a control the width left after a 24 DIP gutter on the right,
	// independent of the window's DPI or the scroll's content width.
	rowWidth := a.viewport - 80
	if rowWidth > 820 {
		rowWidth = 820
	}
	if rowWidth < 480 {
		rowWidth = 480
	}
	full := func(build func()) {
		ui.Row(c).Width(rowWidth).Children(func() {
			build()
			ui.Box(c).Width(24)
		})
	}

	ui.Scroll(c).Grow(1).Padding(40).Gap(10).Children(func() {
		ui.Text(c, "Agent Voice Notify").FontSize(22).Bold()
		ui.Textf(c, "队列 %d · %s", queue, engineLabel(ttsStatus)).FontSize(12).TextColor(t.TextMuted)
		if paused(cfg) {
			ui.Text(c, "已暂停播报").FontSize(12).TextColor(t.Warning)
		}

		section("通知")
		fieldLabel("启用通知")
		enabledChanged := ui.Switch(c, &a.ui.enabled).Label("启用通知").Changed()
		fieldLabel(fmt.Sprintf("音量  %.0f", a.ui.volume))
		volumeChanged := false
		full(func() {
			volumeChanged = ui.Slider(c, &a.ui.volume, 0, 100).Label("音量").Grow(1).Changed()
		})
		fieldLabel(fmt.Sprintf("语速  %.1f", a.ui.rate))
		rateChanged := false
		full(func() {
			rateChanged = ui.Slider(c, &a.ui.rate, -5, 5).Label("语速").Grow(1).Changed()
		})
		fieldLabel("试听")
		full(func() {
			ui.TextInput(c, &a.ui.testText).Placeholder("试听文本，留空用默认").Grow(1)
		})
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c, "试听").Clicked() {
				a.testSpeech()
			}
			if ui.Button(c, "暂停 30 分钟").Clicked() {
				a.pause(30)
			}
			if ui.Button(c, "恢复").Clicked() {
				a.pause(0)
			}
		})
		if warning := engineWarning(ttsStatus); warning != "" {
			ui.Text(c, warning).FontSize(11).TextColor(t.Warning)
		}

		ui.Divider(c)
		section("播报与摘要")
		fieldLabel("详略")
		verbosityChanged := false
		full(func() {
			verbosityChanged = ui.Select(c, &a.ui.verbosity, verbosityLabels).Label("详略").Grow(1).Changed()
		})
		fieldLabel("触发")
		triggerChanged := false
		full(func() {
			triggerChanged = ui.Select(c, &a.ui.trigger, triggerLabels).Label("触发").Grow(1).Changed()
		})
		fieldLabel("摘要")
		summaryModeChanged := false
		full(func() {
			summaryModeChanged = ui.Select(c, &a.ui.summaryMode, summaryLabels).Label("摘要").Grow(1).Changed()
		})
		fieldLabel("模型")
		modelChanged := false
		full(func() {
			modelChanged = ui.TextInput(c, &a.ui.summaryModel).Placeholder("deepseek-flash").Grow(1).Changed()
		})
		fieldLabel("API Key")
		keyChanged := false
		full(func() {
			keyChanged = ui.TextInput(c, &a.ui.summaryKey).Placeholder("sk-...").Grow(1).Changed()
		})
		ui.Text(c, "摘要只读取最后一条回复或 transcript 工作记录，不会复述你的 prompt。").FontSize(11).TextColor(t.TextMuted)
		if enabledChanged || volumeChanged || rateChanged || verbosityChanged || triggerChanged || summaryModeChanged || modelChanged || keyChanged {
			a.applyUI()
		}

		ui.Divider(c)
		section("Hooks")
		installed := 0
		for _, hook := range hooks {
			if hook.Installed {
				installed++
			}
		}
		ui.Textf(c, "%d 个已安装", installed).FontSize(12)
		for _, hook := range hooks {
			if !hook.Installed && hook.Note == "" {
				continue
			}
			line := hook.Label
			if hook.Installed {
				line += " · 已安装"
			} else {
				line += " · 未安装"
			}
			if hook.Note != "" {
				line += " · " + hook.Note
			}
			color := t.TextMuted
			if hook.Note != "" {
				color = t.Warning
			}
			ui.Text(c, line).FontSize(11).TextColor(color)
		}
		if ui.Button(c, "安装 / 修复 Hooks").Clicked() {
			go func() {
				a.setHooks(InstallHooks())
			}()
		}

		ui.Divider(c)
		section("最近播报")
		full(func() {
			ui.List(c, nil, len(events), func(i int) {
				event := events[i]
				ui.Column(c).Gap(2).Padding(4, 6).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, timeLabel(event.TS)).FontSize(11).TextColor(t.TextMuted)
						ui.Text(c, label(event)).FontSize(11)
						ui.Text(c, truncate(event.Project, 24)).FontSize(11).TextColor(t.TextMuted)
					})
					ui.Text(c, truncate(event.Text, 180)).FontSize(12)
				})
			}).Height(240).Grow(1).Children(func() {
				if len(events) == 0 {
					ui.Text(c, "还没有播报").TextColor(t.TextMuted).Padding(8)
				}
			})
		})
	})
}

func (a *appState) testSpeech() {
	text := strings.TrimSpace(a.ui.testText)
	if text == "" {
		text = "语音通知已经就绪。"
	}
	a.tts.Enqueue(text)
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
	if err := a.daemon.Start(); err != nil {
		// Another instance owns the port; ask it to show its window.
		client := http.Client{Timeout: 1500 * time.Millisecond}
		_, _ = client.Post("http://127.0.0.1:38472/api/show", "application/json", strings.NewReader("{}"))
		mygo.App.Quit()
		return
	}

	hidden := mygo.App.WasOpenedAtLogin()
	display := mygo.Screen.PrimaryDisplay()
	scale := display.ScaleFactor
	if scale <= 0 {
		scale = 1
	}
	a.scale = scale
	width := int(900 * scale)
	height := int(800 * scale)
	if width > display.Bounds.Width-80 {
		width = display.Bounds.Width - 80
	}
	if height > display.Bounds.Height-80 {
		height = display.Bounds.Height - 80
	}
	a.viewport = float32(width) / float32(scale)
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "Agent Voice Notify",
		Width:     width,
		Height:    height,
		MinWidth:  int(600 * scale),
		MinHeight: int(500 * scale),
		Hidden:    hidden,
		Content:   ui.View(a.view),
	})
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.win.Hide()
		}
	})
	a.win.OnClosed(func() {
		if a.quitting {
			mygo.App.Quit()
		}
	})
	if width, _ := a.win.ContentSize(); width > 0 {
		a.contentWidth = width
	}
	if display := mygo.Screen.PrimaryDisplay(); display.ScaleFactor > 0 {
		a.scale = display.ScaleFactor
	}
	a.win.OnResize(func() {
		if width, _ := a.win.ContentSize(); width > 0 {
			a.contentWidth = width
			if a.scale > 0 {
				a.viewport = float32(width) / float32(a.scale)
			}
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
	})

	if runtime.GOOS == "windows" {
		_ = exec.Command("reg", "delete", `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, "/v", "AgentVoiceNotify", "/f").Run()
		if !mygo.App.OpenAtLogin() {
			_ = mygo.App.SetOpenAtLogin(true)
		}
	}
	installOMP()
	a.hooks = HookStatuses()
	if !anyHookInstalled(a.hooks) {
		a.hooks = InstallHooks()
	}
	a.createTray()
	if !hidden {
		a.win.Show()
	}
}

func anyHookInstalled(hooks []HookStatus) bool {
	for _, hook := range hooks {
		if hook.Installed {
			return true
		}
	}
	return false
}

func (a *appState) createTray() {
	loginItem := &mygo.MenuItem{
		Label:   "开机启动",
		Type:    mygo.MenuItemCheckbox,
		Checked: mygo.App.OpenAtLogin(),
		Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			_ = mygo.App.SetOpenAtLogin(item.IsChecked())
		},
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:    iconPNG,
		ToolTip: "Agent Voice Notify",
		Menu: mygo.NewMenu([]*mygo.MenuItem{
			{Label: "打开窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
			{Label: "试听", Click: func(*mygo.MenuItem, *mygo.Window) { a.tts.Enqueue("语音通知已经就绪。") }},
			loginItem,
			mygo.Separator(),
			{Label: "暂停 30 分钟", Click: func(*mygo.MenuItem, *mygo.Window) { a.pause(30) }},
			{Label: "恢复播报", Click: func(*mygo.MenuItem, *mygo.Window) { a.pause(0) }},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}),
	})
	if err == nil {
		a.tray = tray
		tray.OnClick(func() { a.show() })
	}
	if runtime.GOOS == "darwin" {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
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
	payload := map[string]any{}
	if len(strings.TrimSpace(string(data))) > 0 {
		if json.Unmarshal(data, &payload) != nil {
			payload = map[string]any{"message": string(data), "hook_event_name": event}
		}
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
	client := http.Client{Timeout: 1500 * time.Millisecond}
	response, err := client.Post(base+"/api/event?"+query.Encode(), "application/json", strings.NewReader(string(body)))
	if err != nil {
		hookLog(agent + " " + err.Error())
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

func runInstall() {
	for _, hook := range InstallHooks() {
		state := "未安装"
		if hook.Installed {
			state = "已安装"
		}
		fmt.Printf("%-8s %s  %s", hook.Label, state, hook.Note)
		fmt.Println()
	}
}

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "hook":
			runHook(os.Args[2:])
			return
		case "install":
			runInstall()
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
