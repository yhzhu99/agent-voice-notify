package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestInstallAndRemoveAgyHookPreservesExistingAndIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	hooksPath := filepath.Join(dir, ".gemini", "config", "hooks.json")

	initial := map[string]any{
		"lint-checker": map[string]any{
			"PostToolUse": []any{
				map[string]any{
					"matcher": "run_command",
					"hooks":   []any{map[string]any{"type": "command", "command": "./lint.sh"}},
				},
			},
		},
	}
	if err := writeJSONMap(hooksPath, initial); err != nil {
		t.Fatalf("write initial hooks.json: %v", err)
	}

	cmd := `"/tmp/avn" hook --agent agy --url http://127.0.0.1:38472 --marker agent-voice-notify --event Stop`
	if err := installAgyHook(hooksPath, cmd); err != nil {
		t.Fatalf("installAgyHook: %v", err)
	}
	if !hookInstalled(hooksPath) {
		t.Fatalf("expected hookInstalled to be true")
	}

	data := readJSONMap(hooksPath)
	if _, ok := data["lint-checker"]; !ok {
		t.Fatalf("expected existing lint-checker hook to be preserved")
	}
	if _, ok := data[hookMarker]; !ok {
		t.Fatalf("expected %s hook entry to exist", hookMarker)
	}

	past := time.Now().Add(-10 * time.Minute).Truncate(time.Second)
	if err := os.Chtimes(hooksPath, past, past); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if err := installAgyHook(hooksPath, cmd); err != nil {
		t.Fatalf("second installAgyHook: %v", err)
	}
	info, err := os.Stat(hooksPath)
	if err != nil {
		t.Fatalf("stat hooks.json: %v", err)
	}
	if !info.ModTime().Equal(past) {
		t.Fatalf("expected unchanged hooks.json mtime %v, got %v", past, info.ModTime())
	}

	removeAgyHook(hooksPath)
	if hookInstalled(hooksPath) {
		t.Fatalf("expected hookInstalled to be false after removeAgyHook")
	}
	after := readJSONMap(hooksPath)
	if _, ok := after["lint-checker"]; !ok {
		t.Fatalf("expected lint-checker to remain after removeAgyHook")
	}
	if _, ok := after[hookMarker]; ok {
		t.Fatalf("expected %s entry to be deleted", hookMarker)
	}
}

func TestInstallHooksIncludesLocalAntigravity(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	statuses := InstallHooks()
	var found *HookStatus
	for i := range statuses {
		if statuses[i].Agent == "agy" {
			found = &statuses[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected agy in HookStatuses, got %+v", statuses)
	}
	if found.Label != "Antigravity" {
		t.Fatalf("expected label Antigravity, got %q", found.Label)
	}
	if !found.Installed {
		t.Fatalf("expected agy hook to be installed")
	}

	UninstallHooks()
	for _, st := range HookStatuses() {
		if st.Agent == "agy" && st.Installed {
			t.Fatalf("expected agy hook to be uninstalled")
		}
	}
}

func writeJSONLines(t *testing.T, path string, rows []map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	var buf bytes.Buffer
	for _, row := range rows {
		b, err := json.Marshal(row)
		if err != nil {
			t.Fatalf("marshal row: %v", err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write jsonl: %v", err)
	}
}

func TestNormalizeAgyTranscriptAndTurnDuration(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	repoDir := filepath.Join(home, "agent-voice-notify")
	if err := os.MkdirAll(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}

	now := time.Now().UTC()
	turn1At := now.Add(-2 * time.Hour).Format(time.RFC3339Nano)
	turn2At := now.Add(-12 * time.Second).Format(time.RFC3339Nano)

	transcriptPath := filepath.Join(home, "brain", "conv-1", ".system_generated", "logs", "transcript.jsonl")
	writeJSONLines(t, transcriptPath, []map[string]any{
		{
			"step_index": 0,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": turn1At,
			"content":    "<USER_REQUEST>\n第一轮旧问题\n</USER_REQUEST>",
		},
		{
			"step_index": 1,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"created_at": turn1At,
			"content":    "这是两小时前的旧回复。",
		},
		{
			"step_index": 2,
			"source":     "USER_EXPLICIT",
			"type":       "USER_INPUT",
			"created_at": turn2At,
			"content":    "<USER_REQUEST>\n接入 antigravity\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nThe current local time is: ...\n</ADDITIONAL_METADATA>",
		},
		{
			"step_index": 3,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"created_at": turn2At,
			"thinking":   "internal chain of thought that should never be spoken",
			"tool_calls": []any{map[string]any{"name": "read_file"}},
		},
		{
			"step_index": 4,
			"source":     "MODEL",
			"type":       "GENERIC",
			"created_at": turn2At,
			"content":    "Created At: ...\nShowing lines 1-100 of hooks.go",
		},
		{
			"step_index": 5,
			"source":     "MODEL",
			"type":       "PLANNER_RESPONSE",
			"created_at": now.Format(time.RFC3339Nano),
			"thinking":   "final internal thought",
			"content":    "已完成 Antigravity 本地 Hook 接入并补齐测试。",
		},
	})

	payload := map[string]any{
		"conversationId":    "conv-1",
		"workspacePaths":    []any{repoDir},
		"transcriptPath":    transcriptPath,
		"executionNum":      float64(1),
		"terminationReason": "NO_TOOL_CALL",
		"fullyIdle":         true,
	}

	ev, skip := Normalize("agy", payload, "", home, "Stop")
	if skip != "" {
		t.Fatalf("unexpected skip: %q", skip)
	}
	if ev.Message != "已完成 Antigravity 本地 Hook 接入并补齐测试。" {
		t.Fatalf("unexpected message: %q", ev.Message)
	}
	if ev.UserMessage != "接入 antigravity" {
		t.Fatalf("unexpected userMessage: %q", ev.UserMessage)
	}
	if ev.Project != "agent-voice-notify" {
		t.Fatalf("unexpected project: %q", ev.Project)
	}
	if ev.State != "completed" || ev.Kind != "turn_end" {
		t.Fatalf("unexpected state/kind: %s / %s", ev.State, ev.Kind)
	}
	if ev.DurationMs < 5000 || ev.DurationMs > 60000 {
		t.Fatalf("expected single-turn duration around 12s, got %dms", ev.DurationMs)
	}
}

func TestNormalizeAgyTruncatedContentAndMultiTurnDedupe(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	logDir := filepath.Join(home, "brain", "conv-2", ".system_generated", "logs")
	compactPath := filepath.Join(logDir, "transcript.jsonl")
	fullPath := filepath.Join(logDir, "transcript_full.jsonl")
	now := time.Now().UTC().Format(time.RFC3339Nano)

	writeJSONLines(t, compactPath, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 1</USER_REQUEST>"},
		{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "前缀\n<truncated 512 bytes>\n后缀", "truncated_fields": []any{"content"}},
	})
	writeJSONLines(t, fullPath, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 1</USER_REQUEST>"},
		{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "前缀完整未截断正文后缀"},
	})

	payload1 := map[string]any{
		"conversationId":    "conv-2",
		"transcriptPath":    compactPath,
		"executionNum":      float64(1),
		"terminationReason": "NO_TOOL_CALL",
		"fullyIdle":         true,
	}
	ev1, skip := Normalize("agy", payload1, "", home, "Stop")
	if skip != "" {
		t.Fatalf("unexpected skip: %q", skip)
	}
	if ev1.Message != "前缀完整未截断正文后缀" {
		t.Fatalf("expected full content from transcript_full.jsonl, got %q", ev1.Message)
	}

	store := NewStore()
	if store.IsDuplicate(dedupeKey(ev1), 10*time.Minute) {
		t.Fatalf("first delivery of turn 1 should not be duplicate")
	}
	if !store.IsDuplicate(dedupeKey(ev1), 10*time.Minute) {
		t.Fatalf("repeat delivery of turn 1 should be duplicate")
	}

	// Simulate Turn 2 in the same conversation within 10 minutes (executionNum is still 1).
	writeJSONLines(t, compactPath, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 1</USER_REQUEST>"},
		{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "第一轮"},
		{"step_index": 2, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 2</USER_REQUEST>"},
		{"step_index": 3, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "第二轮新回复"},
	})
	ev2, skip := Normalize("agy", payload1, "", home, "Stop")
	if skip != "" {
		t.Fatalf("unexpected skip on turn 2: %q", skip)
	}
	if ev2.Message != "第二轮新回复" {
		t.Fatalf("unexpected turn 2 message: %q", ev2.Message)
	}
	if store.IsDuplicate(dedupeKey(ev2), 10*time.Minute) {
		t.Fatalf("turn 2 in the same conversation must not be dropped as duplicate (turnID=%q vs %q)", ev2.TurnID, ev1.TurnID)
	}
}

func TestNormalizeAgySkipsAndErrorBoundary(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	if _, skip := Normalize("agy", map[string]any{"fullyIdle": false}, "", home, "Stop"); skip != "background-tasks-running" {
		t.Fatalf("expected background-tasks-running skip, got %q", skip)
	}
	if _, skip := Normalize("agy", map[string]any{"fullyIdle": true, "terminationReason": "USER_CANCELED"}, "", home, "Stop"); skip != "user-canceled" {
		t.Fatalf("expected user-canceled skip, got %q", skip)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	transcriptPath := filepath.Join(home, "transcript.jsonl")
	writeJSONLines(t, transcriptPath, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 1</USER_REQUEST>"},
		{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "第一轮回复不应泄漏到报错轮"},
		{"step_index": 2, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>turn 2</USER_REQUEST>"},
		{"step_index": 3, "source": "MODEL", "type": "GENERIC", "created_at": now, "content": "tool stdout dump"},
	})

	ev, skip := Normalize("agy", map[string]any{
		"conversationId":    "conv-err",
		"transcriptPath":    transcriptPath,
		"terminationReason": "ERROR",
		"error":             "quota exhausted",
		"fullyIdle":         true,
	}, "", home, "Stop")
	if skip != "" {
		t.Fatalf("unexpected skip: %q", skip)
	}
	if ev.State != "error" || ev.Kind != "error" {
		t.Fatalf("expected error state/kind, got %s/%s", ev.State, ev.Kind)
	}
	if ev.Message != "" {
		t.Fatalf("expected empty message on mid-turn error without leaking prior turn, got %q", ev.Message)
	}
}

func TestDaemonEventForwardsEnvelopeEventForAgy(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cfg := defaultConfig()
	cfg.Enabled = false // avoid spawning audio while verifying event ingestion
	logger := log.New(io.Discard, "", 0)
	store := NewStore()
	tts := NewTTS(func() Config { return cfg }, logger)
	announcer := NewAnnouncer(func() Config { return cfg }, store, tts, nil, logger)
	daemon := NewDaemon(func() Config { return cfg }, nil, store, tts, announcer, nil, nil, logger)

	body, _ := json.Marshal(map[string]any{
		"event": "SessionStart",
		"cwd":   home,
		"payload": map[string]any{
			"conversationId": "conv-session",
		},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/event?agent=agy", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	daemon.event(rec, req)
	if rec.Code != 202 {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["reason"] != "session-start" {
		t.Fatalf("expected envelope Event SessionStart to be forwarded for agy, got %+v", resp)
	}
}

func TestEndToEndRunHookAgyToAnnouncerQueue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	now := time.Now().UTC().Format(time.RFC3339Nano)
	transcriptPath := filepath.Join(home, "brain", "conv-e2e", ".system_generated", "logs", "transcript.jsonl")
	writeJSONLines(t, transcriptPath, []map[string]any{
		{"step_index": 0, "source": "USER_EXPLICIT", "type": "USER_INPUT", "created_at": now, "content": "<USER_REQUEST>测试播报</USER_REQUEST>"},
		{"step_index": 1, "source": "MODEL", "type": "PLANNER_RESPONSE", "created_at": now, "content": "已完成端到端联调测试并确认无回归。"},
	})

	cfg := defaultConfig()
	cfg.Summary.Mode = "local"
	cfg.CoalesceMs = 300
	logger := log.New(io.Discard, "", 0)
	store := NewStore()
	tts := NewTTS(func() Config { return cfg }, logger) // do not call Start() so we can inspect tts.queue directly
	done := make(chan Event, 1)
	announcer := NewAnnouncer(func() Config { return cfg }, store, tts, func(ev Event) {
		select {
		case done <- ev:
		default:
		}
	}, logger)
	daemon := NewDaemon(func() Config { return cfg }, nil, store, tts, announcer, nil, nil, logger)
	srv := httptest.NewServer(http.HandlerFunc(daemon.handle))
	defer srv.Close()

	stdinPayload, _ := json.Marshal(map[string]any{
		"conversationId":    "conv-e2e",
		"workspacePaths":    []any{home},
		"transcriptPath":    transcriptPath,
		"lastUserInput":     "测试播报",
		"executionNum":      1,
		"terminationReason": "NO_TOOL_CALL",
		"fullyIdle":         true,
	})

	origStdin, origStdout := os.Stdin, os.Stdout
	inR, inW, _ := os.Pipe()
	outR, outW, _ := os.Pipe()
	os.Stdin = inR
	os.Stdout = outW
	defer func() {
		os.Stdin = origStdin
		os.Stdout = origStdout
	}()

	_, _ = inW.Write(stdinPayload)
	_ = inW.Close()

	runHook([]string{"--agent", "agy", "--url", srv.URL, "--marker", hookMarker, "--event", "Stop"})
	_ = outW.Close()

	hookOut, _ := io.ReadAll(outR)
	var outObj map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(hookOut), &outObj); err != nil {
		t.Fatalf("expected valid JSON hook output on stdout, got %q: %v", string(hookOut), err)
	}

	select {
	case stored := <-done:
		if stored.Agent != "agy" {
			t.Fatalf("expected agent agy, got %q", stored.Agent)
		}
		spoken := <-tts.queue
		want := "Antigravity，完成。端到端联调测试并确认无回归。"
		if spoken != want {
			t.Fatalf("expected spoken text %q, got %q", want, spoken)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for announcer flush")
	}
}

func TestNonAgyNormalizeRemainsUnchanged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	transcriptPath := filepath.Join(home, "codex.jsonl")
	writeJSONLines(t, transcriptPath, []map[string]any{
		{"type": "task_complete", "payload": map[string]any{"type": "task_complete", "last_agent_message": "Codex reply intact."}},
	})
	ev, skip := Normalize("codex", map[string]any{
		"session_id":      "sess-1",
		"turn_id":         "turn-42",
		"transcript_path": transcriptPath,
	}, "", home, "")
	if skip != "" {
		t.Fatalf("unexpected skip: %q", skip)
	}
	if ev.Message != "Codex reply intact." || ev.TurnID != "turn-42" {
		t.Fatalf("unexpected codex event: %+v", ev)
	}
}
