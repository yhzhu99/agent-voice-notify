package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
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
	if response.Code != http.StatusAccepted || result["skipped"] != "codex-thread-metadata" {
		t.Fatalf("status=%d, result=%v", response.Code, result)
	}
}

func newTestDaemon(t *testing.T) *Daemon {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)

	cfg := defaultConfig()
	logger := log.New(io.Discard, "", 0)
	store := NewStore()
	getCfg := func() Config { return cfg }
	setCfg := func(next Config) { cfg = next }
	tts := NewTTS(getCfg, logger)
	announcer := NewAnnouncer(getCfg, store, tts, nil, logger)
	return NewDaemon(getCfg, setCfg, store, tts, announcer, nil, nil, logger)
}

func TestDaemonServesConsoleAndIcon(t *testing.T) {
	d := newTestDaemon(t)

	for _, path := range []string{"/", "/index.html", "/ui/deadbeef"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		d.handle(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", path, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Fatalf("GET %s content-type = %q, want text/html", path, ct)
		}
		body := rec.Body.String()
		for _, marker := range []string{
			`data-tab="notify"`,
			`data-tab="summary"`,
			`data-tab="hooks"`,
			`data-tab="recent"`,
			`src="/icon.png"`,
		} {
			if !strings.Contains(body, marker) {
				t.Fatalf("GET %s missing expected UI marker %q", path, marker)
			}
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/icon.png", nil)
	rec := httptest.NewRecorder()
	d.handle(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /icon.png status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("GET /icon.png content-type = %q, want image/png", ct)
	}
	pngMagic := []byte{0x89, 'P', 'N', 'G'}
	if !bytes.HasPrefix(rec.Body.Bytes(), pngMagic) {
		t.Fatalf("GET /icon.png body does not start with PNG signature")
	}
}

func TestDaemonEventsLimitAndConfigPatch(t *testing.T) {
	d := newTestDaemon(t)
	d.store.Add(Event{Agent: "codex", State: "completed", Text: "Codex，完成。第一条。"})
	d.store.Add(Event{Agent: "claude", State: "blocked", Text: "Claude，等你确认。第二条。"})
	d.store.Add(Event{Agent: "gemini", State: "error", Text: "Gemini，出错。第三条。"})

	req := httptest.NewRequest(http.MethodGet, "/api/events?limit=2", nil)
	rec := httptest.NewRecorder()
	d.handle(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/events?limit=2 status = %d, want 200", rec.Code)
	}
	var got []Event
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(got))
	}
	if got[0].Agent != "gemini" || got[1].Agent != "claude" {
		t.Fatalf("events order = [%s, %s], want [gemini, claude]", got[0].Agent, got[1].Agent)
	}

	patchBody := strings.NewReader(`{"volume":85,"summary":{"mode":"local","model":"deepseek-flash","apiKey":""}}`)
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/config", patchBody)
	patchRec := httptest.NewRecorder()
	d.handle(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/config status = %d, want 200", patchRec.Code)
	}
	var updated Config
	if err := json.Unmarshal(patchRec.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode patched config: %v", err)
	}
	if updated.Volume != 85 || updated.Summary.Mode != "local" {
		t.Fatalf("unexpected patched config: volume=%v mode=%q", updated.Volume, updated.Summary.Mode)
	}
}
