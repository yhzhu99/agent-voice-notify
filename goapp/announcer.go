package main

import (
	"fmt"
	"log"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type Announcer struct {
	mu        sync.Mutex
	getConfig func() Config
	store     *Store
	tts       *TTS
	pending   []Event
	timer     *time.Timer
	onEvent   func(Event)
	logger    *log.Logger
}

func NewAnnouncer(getConfig func() Config, store *Store, tts *TTS, onEvent func(Event), logger *log.Logger) *Announcer {
	return &Announcer{getConfig: getConfig, store: store, tts: tts, onEvent: onEvent, logger: logger}
}

func dedupeKey(event Event) string {
	turn := event.TurnID
	if turn == "" {
		turn = fmt.Sprintf("%d|%s", event.TS/60000, truncate(event.Message, 80))
	}
	return strings.Join([]string{event.Agent, event.Distro, event.SessionID, turn, event.State}, "|")
}

func (a *Announcer) Submit(event Event) (bool, string) {
	cfg := a.getConfig()
	if event.Kind == "session_start" {
		a.store.StartSession(event.Agent, event.SessionID, event.Project)
		return false, "session-start"
	}
	a.store.StartSession(event.Agent, event.SessionID, event.Project)
	if event.DurationMs == 0 {
		event.DurationMs = a.store.DurationFor(event.Agent, event.SessionID)
	}
	if a.store.IsDuplicate(dedupeKey(event), 10*time.Minute) {
		return false, "duplicate"
	}
	if ok, reason := ShouldSpeak(event, cfg, time.Now()); !ok {
		return false, reason
	}

	a.mu.Lock()
	a.pending = append(a.pending, event)
	if a.timer != nil {
		a.timer.Stop()
	}
	a.timer = time.AfterFunc(time.Duration(max(300, cfg.CoalesceMs))*time.Millisecond, a.flush)
	a.mu.Unlock()
	return true, ""
}

func (a *Announcer) ClearPending() {
	a.mu.Lock()
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	a.pending = nil
	a.mu.Unlock()
}

func (a *Announcer) flush() {
	a.mu.Lock()
	events := a.pending
	a.pending = nil
	a.mu.Unlock()
	if len(events) == 0 {
		return
	}
	cfg := a.getConfig()
	var active []Event
	for _, event := range events {
		if ok, _ := ShouldSpeak(event, cfg, time.Now()); ok {
			active = append(active, event)
		}
	}
	if len(active) == 0 {
		return
	}

	summaries := make([]string, len(active))
	if cfg.Verbosity != "minimal" && len(active) <= 3 {
		var wg sync.WaitGroup
		for i := range active {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				text, err := summarize(active[i], cfg)
				if err != nil {
					a.logger.Printf("deepseek summary failed: %v", err)
					return
				}
				summaries[i] = text
			}(i)
		}
		wg.Wait()
	}

	// Re-check policy after async LLM summarization so disabling/pausing mid-flight
	// never emits a delayed announcement.
	cfg = a.getConfig()
	var stillActive []Event
	var stillSummaries []string
	for i, event := range active {
		if ok, _ := ShouldSpeak(event, cfg, time.Now()); ok {
			stillActive = append(stillActive, event)
			stillSummaries = append(stillSummaries, summaries[i])
		}
	}
	if len(stillActive) == 0 {
		return
	}

	text := buildText(stillActive, cfg, stillSummaries)
	a.tts.Enqueue(text)
	for i := range stillActive {
		stillActive[i].Text = text
		stillActive[i].Speech = "queued"
		stored := a.store.Add(stillActive[i])
		if a.onEvent != nil {
			a.onEvent(stored)
		}
	}
}

var completionPrefix = regexp.MustCompile(`^(?:已完成|完成了|好的|搞定|完成|done|finished)[，,。.!！:：\s]*`)

func localSummary(message string, limit int) string {
	text := cleanForSpeech(message)
	text = completionPrefix.ReplaceAllString(text, "")
	if text == "" {
		return ""
	}
	parts := regexp.MustCompile(`[。！？!?；;]\s*`).Split(text, -1)
	chosen := ""
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if utf8.RuneCountInString(part) >= 8 {
			chosen = part
			break
		}
	}
	if chosen == "" && len(parts) > 0 {
		chosen = strings.TrimSpace(parts[0])
	}
	runes := []rune(chosen)
	if len(runes) > limit {
		runes = runes[:limit]
	}
	out := strings.TrimRight(string(runes), "，,、；; ")
	if out != "" && !strings.ContainsRune("。！？!?", []rune(out)[len([]rune(out))-1]) {
		out += "。"
	}
	return out
}

var agentLabels = map[string]string{
	"agy": "Antigravity", "claude": "Claude", "codex": "Codex",
	"commandcode": "CommandCode", "copilot": "Copilot", "devin": "Devin",
	"droid": "Droid", "dsh": "DSH", "gemini": "Gemini", "grok": "Grok",
	"kimi": "Kimi", "magpie": "Magpie", "omp": "OMP", "opencode": "OpenCode", "pi": "Pi",
	"zcode": "ZCode", "zed": "Zed",
}

func label(event Event) string {
	name := agentLabels[event.Agent]
	if name == "" {
		name = event.Agent
	}
	if event.Distro != "" {
		name += " WSL"
	}
	return name
}

func phrase(event Event) string {
	switch event.State {
	case "error":
		return "出错"
	case "blocked":
		return "等你确认"
	default:
		return "完成"
	}
}

func durationText(ms int64) string {
	seconds := int(ms / 1000)
	if seconds < 60 {
		return fmt.Sprintf("%d 秒", seconds)
	}
	minutes := seconds / 60
	seconds %= 60
	if seconds == 0 {
		return fmt.Sprintf("%d 分钟", minutes)
	}
	return fmt.Sprintf("%d 分 %d 秒", minutes, seconds)
}

func buildAnnouncement(event Event, cfg Config, summaryOverride string) string {
	name := label(event)
	state := phrase(event)
	switch cfg.Verbosity {
	case "minimal":
		return fmt.Sprintf("%s，%s。", name, state)
	}
	summary := summaryOverride
	if summary == "" {
		limit := 60
		if cfg.Verbosity == "detailed" {
			limit = max(80, cfg.MaxChars)
		}
		summary = localSummary(event.Message, limit)
	}
	extra := ""
	if cfg.Verbosity == "detailed" && event.DurationMs > 0 {
		extra = "，用时 " + durationText(event.DurationMs)
	}
	base := fmt.Sprintf("%s，%s%s。", name, state, extra)
	if summary != "" {
		base += summary
	}
	return base
}

func buildText(events []Event, cfg Config, summaries []string) string {
	if len(events) == 1 {
		text := ""
		if len(summaries) > 0 {
			text = summaries[0]
		}
		return buildAnnouncement(events[0], cfg, text)
	}
	items := make([]string, 0, len(events))
	agents := map[string]bool{}
	errors := 0
	for i, event := range events {
		summary := ""
		if i < len(summaries) {
			summary = strings.TrimRight(summaries[i], "。！？!?")
		}
		tail := ""
		if summary != "" {
			tail = "，" + summary
		}
		items = append(items, fmt.Sprintf("%s %s%s", label(event), phrase(event), tail))
		agents[label(event)] = true
		if event.State == "error" {
			errors++
		}
	}
	if len(events) <= 3 {
		return strings.Join(items, "；") + "。"
	}
	names := make([]string, 0, len(agents))
	for name := range agents {
		names = append(names, name)
	}
	suffix := ""
	if errors > 0 {
		suffix = fmt.Sprintf("，其中 %d 个出错", errors)
	}
	return fmt.Sprintf("%d 个任务结束：%s%s。", len(events), strings.Join(names, "、"), suffix)
}
