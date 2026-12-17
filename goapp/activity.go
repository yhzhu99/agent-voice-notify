package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// RunningAgent represents a coding agent turn currently in progress.
type RunningAgent struct {
	Key        string `json:"key"`
	Agent      string `json:"agent"`
	Label      string `json:"label"`
	Distro     string `json:"distro,omitempty"`
	Project    string `json:"project"`
	Cwd        string `json:"cwd,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
	Source     string `json:"source"` // "hook" or "probe"
	StartedAt  int64  `json:"startedAt"`
	LastSeenAt int64  `json:"lastSeenAt"`
	StepCount  int    `json:"stepCount,omitempty"`
	Transcript string `json:"-"`
}

type codexRolloutCacheEntry struct {
	mtimeNs   int64
	size      int64
	sessionID string
	cwd       string
	active    bool
	startedAt int64
}

// ActivityTracker tracks currently executing coding agents from both explicit
// lifecycle hooks (start/heartbeat/stop) and lightweight read-only probes
// (Codex rollout files), with per-agent stale expiration to prevent zombies.
type ActivityTracker struct {
	mu          sync.Mutex
	hooks       map[string]*RunningAgent
	ended       map[string]int64
	dismissed   map[string]int64
	codexCache  map[string]codexRolloutCacheEntry
	codexProbed []RunningAgent
	lastProbeAt time.Time
	aliasesFn   func() map[string]string
	onChange    func()
	nowFn       func() time.Time
	codexHomeFn func() string
}

func NewActivityTracker(aliasesFn func() map[string]string, onChange func()) *ActivityTracker {
	return &ActivityTracker{
		hooks:      map[string]*RunningAgent{},
		ended:      map[string]int64{},
		dismissed:  map[string]int64{},
		codexCache: map[string]codexRolloutCacheEntry{},
		aliasesFn:  aliasesFn,
		onChange:   onChange,
		nowFn:      time.Now,
		codexHomeFn: func() string {
			if root := strings.TrimSpace(os.Getenv("CODEX_HOME")); root != "" {
				return root
			}
			return homePath(".codex")
		},
	}
}

func (t *ActivityTracker) now() time.Time {
	if t != nil && t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

func (t *ActivityTracker) aliases() map[string]string {
	if t != nil && t.aliasesFn != nil {
		if a := t.aliasesFn(); a != nil {
			return a
		}
	}
	return nil
}

func (t *ActivityTracker) notifyChange() {
	if t != nil && t.onChange != nil {
		t.onChange()
	}
}

func runningKey(agent, distro, sessionID, project string) string {
	agent = strings.ToLower(strings.TrimSpace(agent))
	distro = strings.TrimSpace(distro)
	sessionID = strings.TrimSpace(sessionID)
	project = strings.TrimSpace(project)
	if sessionID != "" {
		return agent + "|" + distro + "|" + sessionID
	}
	if project != "" && project != "unknown" {
		return agent + "|" + distro + "|proj:" + project
	}
	return agent + "|" + distro + "|default"
}

func runningLabel(agent, distro string) string {
	name := agentLabels[strings.ToLower(strings.TrimSpace(agent))]
	if name == "" {
		name = agent
	}
	if distro != "" {
		name += " WSL"
	}
	return name
}

func staleTTL(agent string) time.Duration {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "agy":
		// Antigravity fires PreInvocation before every model call.
		return 8 * time.Minute
	case "omp", "pi":
		// OMP and Pi fire turn_start on each step and agent_end when done.
		return 10 * time.Minute
	default:
		// Claude, Gemini, Copilot, OpenCode, Codex fire once per user turn.
		return 15 * time.Minute
	}
}

// MarkStarted records or refreshes an active turn from a lifecycle hook.
func (t *ActivityTracker) MarkStarted(agent, distro, sessionID, project, cwd, transcript string, startedAt int64) {
	if t == nil {
		return
	}
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "" || agent == "unknown" {
		return
	}
	nowMs := t.now().UnixMilli()
	if startedAt <= 0 || startedAt > nowMs+60_000 {
		startedAt = nowMs
	}
	if project == "" || project == "unknown" {
		if cwd != "" {
			project = projectName(cwd, distro, t.aliases())
		}
	}
	key := runningKey(agent, distro, sessionID, project)

	t.mu.Lock()
	delete(t.ended, key)
	delete(t.dismissed, key)
	if existing, ok := t.hooks[key]; ok {
		if existing.StartedAt == 0 || startedAt < existing.StartedAt {
			existing.StartedAt = startedAt
		}
		existing.LastSeenAt = nowMs
		existing.StepCount++
		if project != "" && project != "unknown" {
			existing.Project = project
		}
		if cwd != "" {
			existing.Cwd = cwd
		}
		if transcript != "" {
			existing.Transcript = transcript
		}
		t.mu.Unlock()
		t.notifyChange()
		return
	}
	t.hooks[key] = &RunningAgent{
		Key:        key,
		Agent:      agent,
		Label:      runningLabel(agent, distro),
		Distro:     distro,
		Project:    project,
		Cwd:        cwd,
		SessionID:  sessionID,
		Source:     "hook",
		StartedAt:  startedAt,
		LastSeenAt: nowMs,
		StepCount:  1,
		Transcript: transcript,
	}
	t.mu.Unlock()
	t.notifyChange()
}

// MarkEnded removes a running agent turn on completion, error, or cancellation.
func (t *ActivityTracker) MarkEnded(agent, distro, sessionID, project string) {
	if t == nil {
		return
	}
	agent = strings.ToLower(strings.TrimSpace(agent))
	if agent == "" {
		return
	}
	nowMs := t.now().UnixMilli()
	key := runningKey(agent, distro, sessionID, project)

	changed := false
	t.mu.Lock()
	t.ended[key] = nowMs
	if _, ok := t.hooks[key]; ok {
		delete(t.hooks, key)
		changed = true
	}
	if sessionID != "" && project != "" && project != "unknown" {
		fallback := runningKey(agent, distro, "", project)
		if _, ok := t.hooks[fallback]; ok {
			delete(t.hooks, fallback)
			changed = true
		}
	} else if sessionID == "" {
		// If an end hook omitted sessionID, clear matching agent+distro+project entries.
		for k, item := range t.hooks {
			if item.Agent != agent || item.Distro != distro {
				continue
			}
			if project == "" || project == "unknown" || item.Project == project {
				delete(t.hooks, k)
				t.ended[k] = nowMs
				changed = true
			}
		}
	}
	// Also clear matching probed Codex entries immediately.
	if agent == "codex" && len(t.codexProbed) > 0 {
		kept := t.codexProbed[:0]
		for _, item := range t.codexProbed {
			if item.Key == key || (sessionID != "" && item.SessionID == sessionID) {
				t.ended[item.Key] = nowMs
				changed = true
				continue
			}
			kept = append(kept, item)
		}
		t.codexProbed = kept
	}
	t.mu.Unlock()

	if changed {
		t.notifyChange()
	}
}

// Dismiss manually clears a running agent entry (for example if a process died abruptly).
func (t *ActivityTracker) Dismiss(key string) bool {
	if t == nil || strings.TrimSpace(key) == "" {
		return false
	}
	nowMs := t.now().UnixMilli()
	changed := false

	t.mu.Lock()
	t.dismissed[key] = nowMs
	if _, ok := t.hooks[key]; ok {
		delete(t.hooks, key)
		changed = true
	}
	if len(t.codexProbed) > 0 {
		kept := t.codexProbed[:0]
		for _, item := range t.codexProbed {
			if item.Key == key {
				changed = true
				continue
			}
			kept = append(kept, item)
		}
		t.codexProbed = kept
	}
	t.mu.Unlock()

	if changed {
		t.notifyChange()
	}
	return changed
}

// Running returns the current list of active coding agents, pruning expired entries
// and refreshing lightweight passive probes (throttled to every 2 seconds).
func (t *ActivityTracker) Running() []RunningAgent {
	if t == nil {
		return nil
	}
	now := t.now()
	nowMs := now.UnixMilli()

	t.mu.Lock()
	defer t.mu.Unlock()

	t.pruneLocked(now, nowMs)
	if now.Sub(t.lastProbeAt) >= 2*time.Second {
		t.probeCodexLocked(now)
		t.lastProbeAt = now
	}

	out := make([]RunningAgent, 0, len(t.hooks)+len(t.codexProbed))
	seen := make(map[string]bool, len(t.hooks))
	for k, item := range t.hooks {
		seen[k] = true
		cp := *item
		out = append(out, cp)
	}
	for _, item := range t.codexProbed {
		if seen[item.Key] {
			continue
		}
		if endAt, ok := t.ended[item.Key]; ok && endAt >= item.StartedAt {
			continue
		}
		if disAt, ok := t.dismissed[item.Key]; ok && disAt >= item.StartedAt {
			continue
		}
		out = append(out, item)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt > out[j].StartedAt
		}
		return out[i].Key < out[j].Key
	})
	return out
}

func (t *ActivityTracker) pruneLocked(now time.Time, nowMs int64) {
	for k, item := range t.hooks {
		ttl := staleTTL(item.Agent)
		// If the agent writes to a known transcript file, treat recent writes as heartbeat.
		if item.Transcript != "" && nowMs-item.LastSeenAt > 30_000 {
			if info, err := os.Stat(toReadablePath(item.Transcript, item.Distro)); err == nil {
				modMs := info.ModTime().UnixMilli()
				if modMs > item.LastSeenAt && now.Sub(info.ModTime()) < 3*time.Minute {
					item.LastSeenAt = modMs
				}
			}
		}
		if nowMs-item.LastSeenAt > ttl.Milliseconds() {
			delete(t.hooks, k)
		}
	}
	cutoff := nowMs - int64((30 * time.Minute).Milliseconds())
	for k, ts := range t.ended {
		if ts < cutoff {
			delete(t.ended, k)
		}
	}
	for k, ts := range t.dismissed {
		if ts < cutoff {
			delete(t.dismissed, k)
		}
	}
}

const codexProbeMaxIdle = 4 * time.Minute

// probeCodexLocked passively inspects recently modified Codex rollout files for
// active turns (latest lifecycle event is task_started without task_complete/turn_aborted).
// It caches (mtime, size) per file so idle checks incur zero disk reads.
func (t *ActivityTracker) probeCodexLocked(now time.Time) {
	if t.codexHomeFn == nil {
		return
	}
	root := t.codexHomeFn()
	if root == "" {
		return
	}
	sessionsRoot := filepath.Join(root, "sessions")
	dateDirs := []string{
		filepath.Join(sessionsRoot, now.Format("2006"), now.Format("01"), now.Format("02")),
	}
	// Around midnight, also inspect yesterday's folder so turns crossing 00:00 stay visible.
	if now.Hour() == 0 && now.Minute() < 30 {
		prev := now.Add(-24 * time.Hour)
		dateDirs = append(dateDirs, filepath.Join(sessionsRoot, prev.Format("2006"), prev.Format("01"), prev.Format("02")))
	}

	aliases := t.aliases()
	var active []RunningAgent
	livePaths := map[string]bool{}

	for _, dir := range dateDirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasPrefix(name, "rollout-") || !strings.HasSuffix(name, ".jsonl") {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				continue
			}
			if now.Sub(info.ModTime()) > codexProbeMaxIdle {
				continue
			}
			fullPath := filepath.Join(dir, name)
			livePaths[fullPath] = true

			mtimeNs := info.ModTime().UnixNano()
			size := info.Size()
			cached, ok := t.codexCache[fullPath]
			if !ok || cached.mtimeNs != mtimeNs || cached.size != size {
				cached = parseCodexRolloutState(fullPath, cached.sessionID, cached.cwd, mtimeNs, size, info.ModTime().UnixMilli())
				t.codexCache[fullPath] = cached
			}
			if !cached.active || cached.sessionID == "" {
				continue
			}
			project := projectName(cached.cwd, "", aliases)
			key := runningKey("codex", "", cached.sessionID, project)
			if endAt, ok := t.ended[key]; ok && endAt >= cached.startedAt {
				continue
			}
			if disAt, ok := t.dismissed[key]; ok && disAt >= cached.startedAt {
				continue
			}
			active = append(active, RunningAgent{
				Key:        key,
				Agent:      "codex",
				Label:      "Codex",
				Project:    project,
				Cwd:        cached.cwd,
				SessionID:  cached.sessionID,
				Source:     "probe",
				StartedAt:  cached.startedAt,
				LastSeenAt: info.ModTime().UnixMilli(),
				Transcript: fullPath,
			})
		}
	}

	// Keep cache bounded to recently active files.
	for path := range t.codexCache {
		if !livePaths[path] {
			delete(t.codexCache, path)
		}
	}
	t.codexProbed = active
}

func readHead(path string, maxBytes int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	buf := make([]byte, maxBytes)
	n, _ := f.Read(buf)
	return buf[:n]
}

func parseCodexRolloutState(path, knownSessionID, knownCwd string, mtimeNs, size, modMs int64) codexRolloutCacheEntry {
	entry := codexRolloutCacheEntry{
		mtimeNs:   mtimeNs,
		size:      size,
		sessionID: knownSessionID,
		cwd:       knownCwd,
	}
	if entry.sessionID == "" || entry.cwd == "" {
		head := readHead(path, 16*1024)
		for _, line := range strings.Split(string(head), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var obj map[string]any
			if json.Unmarshal([]byte(line), &obj) != nil {
				continue
			}
			if firstString(obj, "type") == "session_meta" {
				if p, ok := obj["payload"].(map[string]any); ok {
					if entry.sessionID == "" {
						entry.sessionID = firstString(p, "id", "session_id")
					}
					if entry.cwd == "" {
						entry.cwd = firstString(p, "cwd")
					}
				}
				break
			}
		}
	}
	tail := readTail(path, 64*1024)
	lines := strings.Split(string(tail), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var obj map[string]any
		if json.Unmarshal([]byte(line), &obj) != nil {
			continue
		}
		if firstString(obj, "type") != "event_msg" {
			continue
		}
		payload, _ := obj["payload"].(map[string]any)
		if payload == nil {
			continue
		}
		switch firstString(payload, "type") {
		case "task_complete", "turn_aborted":
			entry.active = false
			return entry
		case "task_started":
			entry.active = true
			if ts := parseTimeValue(obj["timestamp"]); ts > 0 {
				entry.startedAt = ts
			} else {
				entry.startedAt = modMs
			}
			return entry
		}
	}
	return entry
}
