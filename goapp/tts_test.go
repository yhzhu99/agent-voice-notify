package main

import (
	"context"
	"io"
	"log"
	"sync"
	"testing"
	"time"
)

func TestTTSStopInterruptsActiveAndDrainsQueue(t *testing.T) {
	cfg := defaultConfig()
	tts := NewTTS(func() Config { return cfg }, log.New(io.Discard, "", 0))

	started := make(chan string, 4)
	canceled := make(chan string, 4)
	var mu sync.Mutex
	var seen []string

	tts.speakHook = func(ctx context.Context, text string, _ Config) error {
		mu.Lock()
		seen = append(seen, text)
		mu.Unlock()
		started <- text
		<-ctx.Done()
		canceled <- text
		return ctx.Err()
	}
	tts.Start()

	tts.Enqueue("first announcement")
	tts.Enqueue("second announcement")
	tts.Enqueue("third announcement")

	select {
	case got := <-started:
		if got != "first announcement" {
			t.Fatalf("expected first announcement to start, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first announcement to start")
	}

	tts.Stop()

	select {
	case got := <-canceled:
		if got != "first announcement" {
			t.Fatalf("expected first announcement to be canceled, got %q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Stop() to cancel active playback")
	}

	// Allow worker loop to settle and confirm queued items never start.
	time.Sleep(80 * time.Millisecond)
	if q := tts.QueueLen(); q != 0 {
		t.Fatalf("expected empty queue after Stop(), got %d", q)
	}
	mu.Lock()
	count := len(seen)
	mu.Unlock()
	if count != 1 {
		t.Fatalf("expected queued announcements to be dropped after Stop(), got %d started (%v)", count, seen)
	}
	if st := tts.Status(); st.Error != "" {
		t.Fatalf("expected clean stop with no error status, got %q", st.Error)
	}
}

func TestTTSSkipsWhenMuted(t *testing.T) {
	cfg := defaultConfig()
	cfg.Volume = 0
	tts := NewTTS(func() Config { return cfg }, log.New(io.Discard, "", 0))

	called := make(chan struct{}, 1)
	tts.speakHook = func(ctx context.Context, text string, _ Config) error {
		called <- struct{}{}
		return nil
	}
	tts.Start()
	tts.Enqueue("should be silent")

	select {
	case <-called:
		t.Fatal("expected volume=0 to skip audio playback")
	case <-time.After(120 * time.Millisecond):
	}
}

func TestAppStateDisablePauseMuteStopsSpeechImmediately(t *testing.T) {
	cases := []struct {
		name   string
		action func(a *appState)
	}{
		{name: "disable", action: func(a *appState) { a.setEnabled(false) }},
		{name: "pause30m", action: func(a *appState) { a.pause(30) }},
		{name: "mute", action: func(a *appState) { a.toggleMute() }},
		{name: "volumeZero", action: func(a *appState) { a.setVolume(0) }},
		{name: "setConfigDisabled", action: func(a *appState) {
			c := a.getConfig()
			c.Enabled = false
			a.setConfig(c)
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			state := newAppState()
			started := make(chan struct{}, 1)
			canceled := make(chan struct{}, 1)
			state.tts.speakHook = func(ctx context.Context, _ string, _ Config) error {
				started <- struct{}{}
				<-ctx.Done()
				canceled <- struct{}{}
				return ctx.Err()
			}
			state.tts.Start()

			// Queue both a pending coalesced event and an active speech item.
			state.announcer.Submit(Event{
				Agent:   "claude",
				Kind:    "turn_end",
				State:   "completed",
				Message: "pending coalesced message",
				TS:      time.Now().UnixMilli(),
			})
			state.tts.Enqueue("currently speaking")
			state.tts.Enqueue("queued next")

			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("speech did not start")
			}

			tc.action(state)

			select {
			case <-canceled:
			case <-time.After(2 * time.Second):
				t.Fatalf("%s did not immediately stop active speech", tc.name)
			}

			state.announcer.mu.Lock()
			pendingCount := len(state.announcer.pending)
			state.announcer.mu.Unlock()
			if pendingCount != 0 {
				t.Fatalf("%s did not clear pending coalesced announcements (%d left)", tc.name, pendingCount)
			}
			if q := state.tts.QueueLen(); q != 0 {
				t.Fatalf("%s did not drain TTS queue (%d left)", tc.name, q)
			}
		})
	}
}
