package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Daemon struct {
	mu        sync.Mutex
	getConfig func() Config
	setConfig func(Config)
	store     *Store
	tts       *TTS
	announcer *Announcer
	onShow    func()
	onQuit    func()
	startedAt int64
	listener  net.Listener
	server    *http.Server
	logger    *log.Logger
}

func NewDaemon(getConfig func() Config, setConfig func(Config), store *Store, tts *TTS, announcer *Announcer, onShow, onQuit func(), logger *log.Logger) *Daemon {
	return &Daemon{
		getConfig: getConfig,
		setConfig: setConfig,
		store:     store,
		tts:       tts,
		announcer: announcer,
		onShow:    onShow,
		onQuit:    onQuit,
		startedAt: time.Now().UnixMilli(),
		logger:    logger,
	}
}

func (d *Daemon) Start() error {
	listener, err := net.Listen("tcp", "127.0.0.1:38472")
	if err != nil {
		return err
	}
	d.listener = listener
	mux := http.NewServeMux()
	mux.HandleFunc("/", d.handle)
	d.server = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := d.server.Serve(listener); err != nil && err != http.ErrServerClosed {
			d.logger.Printf("http server: %v", err)
		}
	}()
	return nil
}

func (d *Daemon) Stop() {
	if d.server != nil {
		_ = d.server.Close()
	}
}

func (d *Daemon) handle(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && (r.URL.Path == "/" || r.URL.Path == "/index.html" || strings.HasPrefix(r.URL.Path, "/ui/")):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(webIndex)
	case r.Method == http.MethodGet && r.URL.Path == "/icon.png":
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(iconPNG)
	case r.Method == http.MethodPost && r.URL.Path == "/api/hooks/install":
		writeJSON(w, 200, map[string]any{"ok": true, "agents": InstallHooks()})
	case r.Method == http.MethodPost && r.URL.Path == "/api/hooks/uninstall":
		UninstallHooks()
		writeJSON(w, 200, map[string]any{"ok": true})
	case r.Method == http.MethodGet && r.URL.Path == "/health":
		writeJSON(w, 200, map[string]any{"ok": true, "pid": os.Getpid(), "uptime": time.Now().UnixMilli() - d.startedAt})
	case r.Method == http.MethodGet && r.URL.Path == "/api/status":
		d.status(w)
	case r.Method == http.MethodGet && r.URL.Path == "/api/config":
		writeJSON(w, 200, d.getConfig())
	case (r.Method == http.MethodPatch || r.Method == http.MethodPost) && r.URL.Path == "/api/config":
		d.patchConfig(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/api/events":
		limit := 100
		if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= 200 {
			limit = v
		}
		writeJSON(w, 200, d.store.Recent(limit))
	case r.Method == http.MethodPost && r.URL.Path == "/api/event":
		d.event(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/notify":
		d.notify(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/test":
		d.test(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/pause":
		d.pause(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/api/shutdown":
		writeJSON(w, 200, map[string]any{"ok": true})
		if d.onQuit != nil {
			go d.onQuit()
		}
	case r.Method == http.MethodPost && r.URL.Path == "/api/show":
		if d.onShow != nil {
			d.onShow()
		}
		writeJSON(w, 200, map[string]any{"ok": true})
	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "not found"})
	}
}

func (d *Daemon) status(w http.ResponseWriter) {
	cfg := d.getConfig()
	recent := d.store.Recent(1)
	var last *Event
	if len(recent) > 0 {
		last = &recent[0]
	}
	writeJSON(w, 200, map[string]any{
		"ok":       true,
		"pid":      os.Getpid(),
		"port":     38472,
		"uptime":   time.Now().UnixMilli() - d.startedAt,
		"config":   cfg,
		"queue":    map[string]any{"size": d.tts.QueueLen()},
		"tts":      d.tts.Status(),
		"recent":   last,
		"platform": runtime.GOOS,
		"agents":   HookStatuses(),
	})
}

func (d *Daemon) patchConfig(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	cfg := d.getConfig()
	current, _ := json.Marshal(cfg)
	var base map[string]json.RawMessage
	_ = json.Unmarshal(current, &base)
	var patch map[string]json.RawMessage
	if err := json.Unmarshal(body, &patch); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	for key, value := range patch {
		base[key] = value
	}
	merged, _ := json.Marshal(base)
	var next Config
	if err := json.Unmarshal(merged, &next); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if err := saveConfig(next); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if d.setConfig != nil {
		d.setConfig(next)
	}
	writeJSON(w, 200, next)
}

func (d *Daemon) event(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	var envelope struct {
		Payload map[string]any `json:"payload"`
		Cwd     string         `json:"cwd"`
		Distro  string         `json:"distro"`
		Event   string         `json:"event"`
	}
	payload := map[string]any{}
	if json.Unmarshal(body, &envelope) == nil && envelope.Payload != nil {
		payload = envelope.Payload
	} else {
		_ = json.Unmarshal(body, &payload)
	}
	agent := r.URL.Query().Get("agent")
	if agent == "" {
		agent = "unknown"
	}
	distro := r.URL.Query().Get("distro")
	if distro == "" {
		distro = envelope.Distro
	}
	eventName := r.URL.Query().Get("event")
	if eventName == "" && agent == "agy" {
		eventName = envelope.Event
	}
	event, skip := Normalize(agent, payload, distro, envelope.Cwd, eventName)
	if skip != "" {
		writeJSON(w, 202, map[string]any{"ok": true, "skipped": skip})
		return
	}
	ok, reason := d.announcer.Submit(event)
	writeJSON(w, 202, map[string]any{"ok": true, "queued": ok, "reason": reason})
}

func (d *Daemon) notify(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text    string `json:"text"`
		Agent   string `json:"agent"`
		Project string `json:"project"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Text == "" {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "text is required"})
		return
	}
	cfg := d.getConfig()
	if !cfg.Enabled || paused(cfg) {
		writeJSON(w, 409, map[string]any{"ok": false, "error": "notifications are disabled or paused"})
		return
	}
	d.tts.Enqueue(body.Text)
	event := Event{Agent: body.Agent, Project: body.Project, Kind: "manual", State: "completed", Message: body.Text, Text: body.Text, Speech: "queued"}
	d.store.Add(event)
	writeJSON(w, 202, map[string]any{"ok": true})
}

func (d *Daemon) test(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if body.Text == "" {
		body.Text = "语音通知测试，音量、语速和详略程度都可以在窗口里调整。"
	}
	d.tts.Enqueue(body.Text)
	writeJSON(w, 202, map[string]any{"ok": true, "text": body.Text})
}

func (d *Daemon) pause(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Minutes float64 `json:"minutes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	cfg := d.getConfig()
	if body.Minutes <= 0 {
		cfg.PausedUntil = 0
	} else {
		cfg.PausedUntil = time.Now().Add(time.Duration(body.Minutes * float64(time.Minute))).UnixMilli()
	}
	_ = saveConfig(cfg)
	if d.setConfig != nil {
		d.setConfig(cfg)
	}
	writeJSON(w, 200, map[string]any{"ok": true, "pausedUntil": cfg.PausedUntil})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (d *Daemon) String() string {
	return fmt.Sprintf("daemon on 127.0.0.1:38472")
}
