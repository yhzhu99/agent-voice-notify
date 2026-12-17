package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestActivityTrackerHookLifecycleAndTTL(t *testing.T) {
	now := time.Date(2026, 12, 17, 20, 0, 0, 0, time.Local)
	tracker := NewActivityTracker(nil, nil)
	tracker.nowFn = func() time.Time { return now }
	tracker.codexHomeFn = func() string { return "" }

	// Initial PreInvocation starts tracking.
	tracker.MarkStarted("agy", "", "conv-1", "agent-voice-notify", "/tmp/agent-voice-notify", "", 0)
	running := tracker.Running()
	if len(running) != 1 {
		t.Fatalf("expected 1 running agent, got %d", len(running))
	}
	if running[0].Agent != "agy" || running[0].Label != "Antigravity" || running[0].Project != "agent-voice-notify" {
		t.Fatalf("unexpected running entry: %+v", running[0])
	}
	initialStart := running[0].StartedAt

	// Follow-up PreInvocation heartbeat preserves StartedAt and increments StepCount.
	now = now.Add(45 * time.Second)
	tracker.MarkStarted("agy", "", "conv-1", "agent-voice-notify", "/tmp/agent-voice-notify", "", 0)
	running = tracker.Running()
	if len(running) != 1 || running[0].StartedAt != initialStart || running[0].StepCount != 2 {
		t.Fatalf("expected heartbeat to preserve start and increment step, got %+v", running)
	}

	// Second agent running simultaneously sorts newest first.
	now = now.Add(15 * time.Second)
	tracker.MarkStarted("claude", "", "sess-2", "KeyPulse", "/tmp/KeyPulse", "", 0)
	running = tracker.Running()
	if len(running) != 2 || running[0].Agent != "claude" || running[1].Agent != "agy" {
		t.Fatalf("expected claude first then agy, got %+v", running)
	}

	// Ending agy removes only agy.
	tracker.MarkEnded("agy", "", "conv-1", "agent-voice-notify")
	running = tracker.Running()
	if len(running) != 1 || running[0].Agent != "claude" {
		t.Fatalf("expected only claude remaining, got %+v", running)
	}

	// Claude expires automatically after its stale TTL (15m) so crashed agents never linger.
	now = now.Add(16 * time.Minute)
	running = tracker.Running()
	if len(running) != 0 {
		t.Fatalf("expected expired claude entry to be pruned, got %+v", running)
	}
}

func TestActivityTrackerCodexRolloutProbe(t *testing.T) {
	now := time.Date(2026, 12, 17, 20, 10, 0, 0, time.Local)
	codexHome := t.TempDir()
	dayDir := filepath.Join(codexHome, "sessions", "2026", "12", "17")
	projectDir := filepath.Join(codexHome, "work", "my-repo")
	if err := os.MkdirAll(filepath.Join(projectDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	activePath := filepath.Join(dayDir, "rollout-2026-12-17T20-08-00-01a11111-1111-7111-8111-111111111111.jsonl")
	donePath := filepath.Join(dayDir, "rollout-2026-12-17T20-05-00-01a22222-2222-7222-8222-222222222222.jsonl")
	abortedPath := filepath.Join(dayDir, "rollout-2026-12-17T20-06-00-01a33333-3333-7333-8333-333333333333.jsonl")
	stalePath := filepath.Join(dayDir, "rollout-2026-12-17T19-40-00-01a44444-4444-7444-8444-444444444444.jsonl")

	startedTS := now.Add(-75 * time.Second).UTC().Format(time.RFC3339Nano)
	writeJSONLines(t, activePath, []map[string]any{
		{"timestamp": startedTS, "type": "session_meta", "payload": map[string]any{"id": "01a11111-1111-7111-8111-111111111111", "cwd": projectDir}},
		{"timestamp": startedTS, "type": "event_msg", "payload": map[string]any{"type": "task_started", "turn_id": "t-1"}},
	})
	writeJSONLines(t, donePath, []map[string]any{
		{"timestamp": startedTS, "type": "session_meta", "payload": map[string]any{"id": "01a22222-2222-7222-8222-222222222222", "cwd": projectDir}},
		{"timestamp": startedTS, "type": "event_msg", "payload": map[string]any{"type": "task_started", "turn_id": "t-2"}},
		{"timestamp": now.UTC().Format(time.RFC3339Nano), "type": "event_msg", "payload": map[string]any{"type": "task_complete", "turn_id": "t-2"}},
	})
	writeJSONLines(t, abortedPath, []map[string]any{
		{"timestamp": startedTS, "type": "session_meta", "payload": map[string]any{"id": "01a33333-3333-7333-8333-333333333333", "cwd": projectDir}},
		{"timestamp": startedTS, "type": "event_msg", "payload": map[string]any{"type": "task_started", "turn_id": "t-3"}},
		{"timestamp": now.UTC().Format(time.RFC3339Nano), "type": "event_msg", "payload": map[string]any{"type": "turn_aborted", "turn_id": "t-3", "reason": "interrupted"}},
	})
	writeJSONLines(t, stalePath, []map[string]any{
		{"timestamp": now.Add(-20 * time.Minute).UTC().Format(time.RFC3339Nano), "type": "session_meta", "payload": map[string]any{"id": "01a44444-4444-7444-8444-444444444444", "cwd": projectDir}},
		{"timestamp": now.Add(-20 * time.Minute).UTC().Format(time.RFC3339Nano), "type": "event_msg", "payload": map[string]any{"type": "task_started", "turn_id": "t-4"}},
	})

	freshMod := now.Add(-10 * time.Second)
	staleMod := now.Add(-10 * time.Minute)
	_ = os.Chtimes(activePath, freshMod, freshMod)
	_ = os.Chtimes(donePath, freshMod, freshMod)
	_ = os.Chtimes(abortedPath, freshMod, freshMod)
	_ = os.Chtimes(stalePath, staleMod, staleMod)

	tracker := NewActivityTracker(nil, nil)
	tracker.nowFn = func() time.Time { return now }
	tracker.codexHomeFn = func() string { return codexHome }

	running := tracker.Running()
	if len(running) != 1 {
		t.Fatalf("expected exactly 1 active Codex rollout, got %+v", running)
	}
	if running[0].Agent != "codex" || running[0].Project != "my-repo" || running[0].Source != "probe" {
		t.Fatalf("unexpected probed codex entry: %+v", running[0])
	}

	// Explicit end clears probed entry immediately even before file mtime expires.
	tracker.MarkEnded("codex", "", "01a11111-1111-7111-8111-111111111111", "my-repo")
	now = now.Add(3 * time.Second)
	if got := tracker.Running(); len(got) != 0 {
		t.Fatalf("expected probed entry suppressed after MarkEnded, got %+v", got)
	}
}

func TestDaemonLiveLifecycleReplayAndDismiss(t *testing.T) {
	d := newTestDaemon(t)
	tracker := NewActivityTracker(func() map[string]string { return d.getConfig().ProjectAliases }, nil)
	tracker.codexHomeFn = func() string { return "" }
	d.SetTracker(tracker)

	// 1. PreInvocation marks Antigravity running without speaking.
	startBody := `{"event":"PreInvocation","cwd":"/tmp/demo-proj","payload":{"conversationId":"conv-live","invocationNum":0,"workspacePaths":["/tmp/demo-proj"]}}`
	rec := httptest.NewRecorder()
	d.handle(rec, httptest.NewRequest(http.MethodPost, "/api/event?agent=agy", strings.NewReader(startBody)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("start event status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got := tracker.Running(); len(got) != 1 || got[0].Project != "demo-proj" {
		t.Fatalf("expected demo-proj running, got %+v", got)
	}

	// 2. GET /api/status exposes running agents.
	statusRec := httptest.NewRecorder()
	d.handle(statusRec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	var statusResp struct {
		Running []RunningAgent `json:"running"`
	}
	if err := json.Unmarshal(statusRec.Body.Bytes(), &statusResp); err != nil {
		t.Fatal(err)
	}
	if len(statusResp.Running) != 1 || statusResp.Running[0].Agent != "agy" {
		t.Fatalf("expected status.running to contain agy, got %+v", statusResp.Running)
	}

	// 3. Cancellation clears running immediately while still skipping speech.
	cancelBody := `{"event":"Stop","cwd":"/tmp/demo-proj","payload":{"conversationId":"conv-live","terminationReason":"USER_CANCELED","fullyIdle":true}}`
	cancelRec := httptest.NewRecorder()
	d.handle(cancelRec, httptest.NewRequest(http.MethodPost, "/api/event?agent=agy", strings.NewReader(cancelBody)))
	if cancelRec.Code != http.StatusAccepted {
		t.Fatalf("cancel status=%d", cancelRec.Code)
	}
	if got := tracker.Running(); len(got) != 0 {
		t.Fatalf("expected running cleared on USER_CANCELED, got %+v", got)
	}

	// 4. Dismiss endpoint clears running entry by key.
	tracker.MarkStarted("claude", "", "sess-dismiss", "demo", "/tmp/demo", "", 0)
	key := tracker.Running()[0].Key
	dismissPayload, _ := json.Marshal(map[string]string{"key": key})
	disRec := httptest.NewRecorder()
	d.handle(disRec, httptest.NewRequest(http.MethodPost, "/api/running/dismiss", bytes.NewReader(dismissPayload)))
	if disRec.Code != http.StatusOK || len(tracker.Running()) != 0 {
		t.Fatalf("dismiss failed: code=%d running=%+v", disRec.Code, tracker.Running())
	}

	// 5. Replay endpoint enqueues speech for a stored event by ID.
	stored := d.store.Add(Event{Agent: "agy", Project: "demo", State: "completed", Text: "Antigravity，完成。测试重播。"})
	replayPayload, _ := json.Marshal(map[string]string{"id": stored.ID})
	repRec := httptest.NewRecorder()
	d.handle(repRec, httptest.NewRequest(http.MethodPost, "/api/replay", bytes.NewReader(replayPayload)))
	if repRec.Code != http.StatusAccepted {
		t.Fatalf("replay status=%d body=%s", repRec.Code, repRec.Body.String())
	}
	select {
	case spoken := <-d.tts.queue:
		if spoken != stored.Text {
			t.Fatalf("replayed %q, want %q", spoken, stored.Text)
		}
	default:
		t.Fatalf("expected replay text enqueued on TTS")
	}
}

func TestInstallHooksAddsLifecycleWithoutBreakingExisting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// Seed existing Claude SessionStart (Rex) and Codex Computer Use config.
	claudePath := filepath.Join(home, ".claude", "settings.json")
	if err := writeJSONMap(claudePath, map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "rex __internal session-start"}}},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// Seed ~/.pi/agent so local Pi extension installs too.
	if err := os.MkdirAll(filepath.Join(home, ".pi", "agent"), 0o755); err != nil {
		t.Fatal(err)
	}

	InstallHooks()

	// Verify Claude has UserPromptSubmit, Stop, SessionEnd, AND preserves Rex SessionStart.
	claudeCfg := readJSONMap(claudePath)
	claudeHooks, _ := claudeCfg["hooks"].(map[string]any)
	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "Stop", "SessionEnd"} {
		arr, _ := claudeHooks[ev].([]any)
		if len(arr) == 0 {
			t.Fatalf("expected Claude hook %s to exist", ev)
		}
	}

	// Verify Antigravity has both PreInvocation and Stop.
	agyCfg := readJSONMap(filepath.Join(home, ".gemini", "config", "hooks.json"))
	agyEntry, _ := agyCfg[hookMarker].(map[string]any)
	if len(agyEntry["PreInvocation"].([]any)) == 0 || len(agyEntry["Stop"].([]any)) == 0 {
		t.Fatalf("expected Antigravity PreInvocation and Stop hooks, got %+v", agyEntry)
	}

	// Verify Codex hooks.json keeps Stop only (does not add untrusted extra events).
	codexCfg := readJSONMap(filepath.Join(home, ".codex", "hooks.json"))
	codexHooks, _ := codexCfg["hooks"].(map[string]any)
	if _, hasPrompt := codexHooks["UserPromptSubmit"]; hasPrompt {
		t.Fatalf("Codex hooks.json must not add UserPromptSubmit so existing /hooks trust stays intact")
	}

	// Verify local Pi extension was installed.
	piPath := filepath.Join(home, ".pi", "agent", "extensions", "agent-voice-notify.ts")
	if !hookInstalled(piPath) {
		t.Fatalf("expected local Pi extension installed at %s", piPath)
	}

	// Uninstall removes our hooks while keeping Rex's SessionStart intact.
	UninstallHooks()
	claudeAfter := readJSONMap(claudePath)
	hooksAfter, _ := claudeAfter["hooks"].(map[string]any)
	if arr, _ := hooksAfter["SessionStart"].([]any); len(arr) != 1 {
		t.Fatalf("expected Rex SessionStart preserved after uninstall, got %+v", hooksAfter)
	}
	for _, ev := range []string{"UserPromptSubmit", "Stop", "SessionEnd"} {
		if arr, _ := hooksAfter[ev].([]any); len(arr) != 0 {
			t.Fatalf("expected Claude %s removed after uninstall, got %+v", ev, arr)
		}
	}
}
