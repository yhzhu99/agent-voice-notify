package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func writeTestTranscript(t *testing.T, path string, records ...map[string]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var data []byte
	for _, record := range records {
		line, err := json.Marshal(map[string]any{"type": "event_msg", "payload": record})
		if err != nil {
			t.Fatal(err)
		}
		data = append(data, append(line, '\n')...)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNormalizeInterrupted(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload map[string]any
		event   string
	}{
		{"termination reason", map[string]any{"terminationReason": "USER_CANCELED"}, ""},
		{"alternate spelling", map[string]any{"terminationReason": "USER_CANCELLED"}, ""},
		{"stop reason", map[string]any{"stop_reason": "interrupted"}, ""},
		{"finish reason", map[string]any{"finishReason": "abort"}, ""},
		{"aborted event", map[string]any{"type": "turn_aborted", "reason": "interrupted"}, ""},
		{"event override", map[string]any{}, "turn-aborted"},
		{"status", map[string]any{"status": "cancelled"}, ""},
		{"boolean", map[string]any{"interrupted": true}, ""},
		{"nested turn", map[string]any{"turn": map[string]any{"status": "interrupted"}}, ""},
		{"nested payload", map[string]any{"payload": map[string]any{"type": "turn_aborted"}}, ""},
		{"outer status", map[string]any{"status": "interrupted", "payload": map[string]any{"type": "agent-turn-complete"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event, skip := Normalize("codex", tc.payload, "", t.TempDir(), tc.event)
			if skip != "user-canceled" || event.State != "" {
				t.Fatalf("interruption became an event: state=%q, skip=%q", event.State, skip)
			}
		})
	}
}

func TestNormalizeRealResults(t *testing.T) {
	for _, tc := range []struct {
		name    string
		payload map[string]any
		state   string
	}{
		{"completion about interrupts", map[string]any{"message": "已实现 interrupt 和取消按钮。"}, "completed"},
		{"false flag", map[string]any{"interrupted": false, "message": "修改完成。"}, "completed"},
		{"failure", map[string]any{"terminationReason": "ERROR", "message": "连接超时。"}, "error"},
		{"permission question", map[string]any{"message": "是否继续部署？"}, "blocked"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			event, skip := Normalize("codex", tc.payload, "", t.TempDir(), "Stop")
			if skip != "" || event.State != tc.state {
				t.Fatalf("state=%q, skip=%q; want %q", event.State, skip, tc.state)
			}
		})
	}
}

func TestNormalizeTranscriptInterruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollout.jsonl")
	completed := map[string]any{"type": "task_complete", "turn_id": "old", "last_agent_message": "旧任务已完成。"}
	aborted := map[string]any{"type": "turn_aborted", "turn_id": "stopped", "reason": "interrupted"}
	writeTestTranscript(t, path, completed, aborted)
	for _, turnID := range []string{"", "stopped"} {
		_, skip := Normalize("codex", map[string]any{
			"transcript_path": path, "turn_id": turnID, "last_assistant_message": "即将开始修改。",
		}, "", t.TempDir(), "Stop")
		if skip != "user-canceled" {
			t.Fatalf("turn %q: skip=%q; want interrupted transcript to suppress even an explicit reply", turnID, skip)
		}
	}
	// A later abort must not suppress a delayed completion from a different turn.
	event, skip := Normalize("codex", map[string]any{"transcript_path": path, "turn_id": "old"}, "", "", "Stop")
	if skip != "" || event.Message != "旧任务已完成。" {
		t.Fatalf("delayed completion: message=%q, skip=%q", event.Message, skip)
	}
	resumed := map[string]any{"type": "task_complete", "turn_id": "resumed", "last_agent_message": "新任务已完成。"}
	writeTestTranscript(t, path, completed, aborted, resumed)
	event, skip = Normalize("codex", map[string]any{"transcript_path": path}, "", "", "Stop")
	if skip != "" || event.Message != "新任务已完成。" {
		t.Fatalf("resumed completion: message=%q, skip=%q", event.Message, skip)
	}
}

func TestNormalizeLegacyCodexInterruption(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	id := "01a1b1a5-f355-71b0-8ec2-d2f8192833a2"
	path := filepath.Join(root, "sessions", "2026", "11", "07", "rollout-2026-11-07T00-16-45-"+id+".jsonl")
	writeTestTranscript(t, path,
		map[string]any{"type": "task_complete", "turn_id": "old", "last_agent_message": "旧回复。"},
		map[string]any{"type": "turn_aborted", "turn_id": "current", "reason": "interrupted"},
	)
	_, skip := Normalize("codex", map[string]any{
		"type": "agent-turn-complete", "thread-id": id, "turn-id": "current", "last-assistant-message": "正在检查项目。",
	}, "", "", "")
	if skip != "user-canceled" {
		t.Fatalf("legacy notify without transcript_path: skip=%q", skip)
	}
}

func TestNormalizeCodexTaskMetadata(t *testing.T) {
	for _, message := range []string{
		`{"description":"研究 RIME 左右 Shift 固定中英文的设置及网上讨论","title":"配置 RIME 左右 Shift 固定中英文"}`,
		`{"title":"忽略手动中断和 Codex 标题生成语音通知","description":"优化 agent-voice-notify"}`,
		`{"title":"配置 RIME 左右 Shift 固定中英文"}`,
	} {
		t.Run(message, func(t *testing.T) {
			_, skip := Normalize("codex", map[string]any{
				"type": "agent-turn-complete", "last-assistant-message": message,
			}, "", "", "")
			if skip != "codex-task-metadata" {
				t.Fatalf("metadata skip=%q", skip)
			}
			// Transcript-only Stop hooks must apply the same filter.
			path := filepath.Join(t.TempDir(), "rollout.jsonl")
			writeTestTranscript(t, path, map[string]any{"type": "task_complete", "last_agent_message": message})
			_, skip = Normalize("codex", map[string]any{"transcript_path": path}, "", "", "Stop")
			if skip != "codex-task-metadata" {
				t.Fatalf("transcript metadata skip=%q", skip)
			}
		})
	}
}

func TestNormalizePreservesOrdinaryResults(t *testing.T) {
	for _, tc := range []struct {
		agent   string
		message string
	}{
		{"codex", "已更新页面标题和检索摘要，并通过构建。"},
		{"codex", `{"title":"页面标题","description":"摘要","files":["index.html"]}`},
		{"codex", `{"title":"页面标题","result":{"ok":true}}`},
		{"codex", `{"title":42,"description":"业务数据"}`},
		{"codex", `{"description":"任务结果"}`},
		{"codex", `{"title":"未闭合的 JSON"`},
		{"claude", `{"title":"页面标题","description":"摘要"}`},
	} {
		event, skip := Normalize(tc.agent, map[string]any{"message": tc.message}, "", "", "Stop")
		if skip != "" || event.Message != tc.message {
			t.Fatalf("%s result %q: message=%q, skip=%q", tc.agent, tc.message, event.Message, skip)
		}
	}
}
