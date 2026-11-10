package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestEventSkipsInterruptionsBeforeAnnouncement(t *testing.T) {
	for _, body := range []string{
		`{"type":"turn_aborted","reason":"interrupted"}`,
		`{"payload":{"terminationReason":"USER_CANCELED"}}`,
		`{"event":"turn-aborted","payload":{"message":"正在修改。"}}`,
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/event?agent=codex", strings.NewReader(body))
		response := httptest.NewRecorder()
		// No announcer or TTS: ignored input must never reach either dependency.
		daemon := &Daemon{}
		daemon.handle(response, request)
		var result map[string]any
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if response.Code != http.StatusAccepted || result["skipped"] != "user-canceled" {
			t.Fatalf("body=%s: status=%d, result=%v", body, response.Code, result)
		}
	}
}

func TestEventSkipsCodexTaskMetadataBeforeAnnouncement(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/event?agent=codex", strings.NewReader(
		`{"payload":{"type":"agent-turn-complete","last-assistant-message":"{\"title\":\"配置 RIME 左右 Shift 固定中英文\",\"description\":\"研究输入法设置\"}"}}`,
	))
	response := httptest.NewRecorder()
	daemon := &Daemon{}
	daemon.handle(response, request)
	var result map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusAccepted || result["skipped"] != "codex-task-metadata" {
		t.Fatalf("status=%d, result=%v", response.Code, result)
	}
}
