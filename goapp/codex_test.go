package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNormalizeCodexSkipsTitleAndRenameMetadata(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	cases := []string{
		`{"description":"基于用户提供的文档制作页面翻动动画","title":"为文档添加翻页动画"}`,
		`{"title":"重命名后的会话标题"}`,
		`{"description":"审阅 PR #596：模型传输超时、提前响应连接泄漏"}`,
		"```json\n{\"title\":\"会话重命名\"}\n```",
	}
	for _, msg := range cases {
		_, skip := Normalize("codex", map[string]any{
			"type":                   "agent-turn-complete",
			"thread-id":              "01a1e37e-70ae-77b3-9da9-0d22cad18883",
			"turn-id":                "01a1e37e-70ef-7a91-9ac4-36935ee45a3b",
			"last-assistant-message": msg,
		}, "", home, "")
		if skip != "codex-thread-metadata" {
			t.Fatalf("expected codex-thread-metadata skip for %q, got %q", msg, skip)
		}
	}
}

func TestNormalizeCodexSkipsEphemeralHelperSessionsAndKeepsPersistedSessions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	realID := "01a1f282-be11-7d63-8705-d3ce93cc3880"
	ephemeralID := "01a1f282-c00b-76e3-8643-d37f4ca6a388"
	archivedID := "01a1eda2-8074-7250-b8a3-f96bafc5a689"
	indexedID := "01a1ee00-f4e2-7262-a1a7-b7d7a9ab9d56"

	startedAt := time.Now().UTC().Add(-9 * time.Second).Format(time.RFC3339Nano)
	rolloutPath := filepath.Join(home, ".codex", "sessions", "2026", "11", "19", "rollout-2026-11-19T14-33-37-"+realID+".jsonl")
	writeJSONLines(t, rolloutPath, []map[string]any{
		{"timestamp": startedAt, "type": "event_msg", "payload": map[string]any{"type": "task_started"}},
	})

	archivedPath := filepath.Join(home, ".codex", "archived_sessions", "rollout-2026-11-18T17-00-00-"+archivedID+".jsonl")
	writeJSONLines(t, archivedPath, []map[string]any{
		{"timestamp": startedAt, "type": "session_meta", "payload": map[string]any{"id": archivedID}},
	})

	indexPath := filepath.Join(home, ".codex", "session_index.jsonl")
	if err := os.WriteFile(indexPath, []byte(`{"id":"`+indexedID+`","thread_name":"existing"}`+"\n"), 0o644); err != nil {
		t.Fatalf("write session_index.jsonl: %v", err)
	}

	// Plain-text rename/helper output from an ephemeral Codex thread (not in sessions/, archived_sessions/, or session_index.jsonl).
	if _, skip := Normalize("codex", map[string]any{
		"type":                   "agent-turn-complete",
		"thread-id":              ephemeralID,
		"turn-id":                "turn-eph-1",
		"last-assistant-message": "修复口型视频预加载超时",
	}, "", home, ""); skip != "codex-ephemeral" {
		t.Fatalf("expected codex-ephemeral skip for unpersisted helper thread, got %q", skip)
	}

	// Real persisted session in sessions/ continues to work and picks up duration from rollout file.
	ev, skip := Normalize("codex", map[string]any{
		"type":                   "agent-turn-complete",
		"thread-id":              realID,
		"turn-id":                "turn-real-1",
		"last-assistant-message": "已完成首屏加载优化并提交。",
	}, "", home, "")
	if skip != "" {
		t.Fatalf("expected persisted session not to be skipped, got %q", skip)
	}
	if ev.Message != "已完成首屏加载优化并提交。" {
		t.Fatalf("unexpected message: %q", ev.Message)
	}
	if ev.DurationMs < 4000 || ev.DurationMs > 60000 {
		t.Fatalf("expected rollout-backed duration around 9s, got %dms", ev.DurationMs)
	}

	// Archived and indexed sessions are also recognized as persisted.
	for _, sid := range []string{archivedID, indexedID} {
		if _, skip := Normalize("codex", map[string]any{
			"type":                   "agent-turn-complete",
			"thread-id":              sid,
			"turn-id":                "turn-" + sid,
			"last-assistant-message": "正常任务回复。",
		}, "", home, ""); skip != "" {
			t.Fatalf("expected session %s to be accepted, got skip=%q", sid, skip)
		}
	}
}

func TestUpsertCodexNotifyPreservesMultilineComputerUseAndAvoidsDuplicates(t *testing.T) {
	cmd := []string{"/Applications/Agent Voice Notify.app/Contents/MacOS/Agent Voice Notify", "hook", "--agent", "codex", "--url", "http://127.0.0.1:38472", "--marker", "agent-voice-notify"}
	prevJSONBytes, _ := json.Marshal(cmd)
	prevJSON := string(prevJSONBytes)

	input := `model = "deepseek/deepseek-v4-flash"
notify = [
    "/Users/yhzhu/.codex/computer-use/Codex Computer Use.app/Contents/SharedSupport/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient",
    "turn-ended",
]
model_provider = "magpie"

[desktop]
notify = ["keep-nested"]
`
	first := upsertCodexNotify([]byte(input), cmd)
	text := string(first)
	if strings.Count(text, "notify = ") != 2 {
		t.Fatalf("expected 1 top-level notify plus 1 nested notify; got:\n%s", text)
	}
	if !strings.Contains(text, "SkyComputerUseClient") || !strings.Contains(text, "--previous-notify") {
		t.Fatalf("expected Computer Use wrapper with --previous-notify, got:\n%s", text)
	}
	spans := findTopLevelNotifySpans(text)
	if len(spans) != 1 {
		t.Fatalf("expected 1 top-level notify span, got %d in:\n%s", len(spans), text)
	}
	elems := parseTOMLStringArray(text[spans[0].start:spans[0].end])
	if len(elems) != 4 || elems[2] != "--previous-notify" || elems[3] != prevJSON {
		t.Fatalf("unexpected notify elements: %#v", elems)
	}
	if !strings.Contains(text, "[desktop]\nnotify = [\"keep-nested\"]") {
		t.Fatalf("nested table notify must remain untouched:\n%s", text)
	}

	// Idempotent on second run even with embedded brackets in --previous-notify JSON.
	second := upsertCodexNotify(first, cmd)
	if string(second) != text {
		t.Fatalf("expected idempotent update:\nfirst:\n%s\nsecond:\n%s", text, string(second))
	}

	// Collapses previously duplicated top-level notify keys back to one valid key.
	duplicated := `notify = [ "/Applications/Agent Voice Notify.app/Contents/MacOS/Agent Voice Notify", "hook" ]
model = "deepseek/deepseek-v4-flash"
notify = [
    "/Users/yhzhu/.codex/computer-use/Codex Computer Use.app/Contents/SharedSupport/SkyComputerUseClient.app/Contents/MacOS/SkyComputerUseClient",
    "turn-ended",
]
`
	repaired := string(upsertCodexNotify([]byte(duplicated), cmd))
	if len(findTopLevelNotifySpans(repaired)) != 1 {
		t.Fatalf("expected duplicate notify keys collapsed to 1, got:\n%s", repaired)
	}
	if !strings.Contains(repaired, "SkyComputerUseClient") || !strings.Contains(repaired, "--previous-notify") {
		t.Fatalf("expected Computer Use preserved when collapsing duplicates, got:\n%s", repaired)
	}
}
