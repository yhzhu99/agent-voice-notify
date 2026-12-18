package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
	edge_tts "github.com/yhzhu99/agent-voice-notify/goapp/internal/edge"
)

type TTSStatus struct {
	Engine string `json:"engine"`
	Error  string `json:"error"`
	At     int64  `json:"at"`
}

type TTS struct {
	mu        sync.Mutex
	getConfig func() Config
	queue     chan string
	itemGens  []uint64
	status    TTSStatus
	onStatus  func()
	logger    *log.Logger

	gen       uint64
	cancelCur context.CancelFunc
	stopCur   func()
	speakHook func(ctx context.Context, text string, cfg Config) error
}

func NewTTS(getConfig func() Config, logger *log.Logger) *TTS {
	return &TTS{
		getConfig: getConfig,
		queue:     make(chan string, 32),
		logger:    logger,
	}
}

func (t *TTS) Start() {
	go func() {
		for text := range t.queue {
			if strings.TrimSpace(text) == "" {
				continue
			}
			t.speak(text)
		}
	}()
}

func (t *TTS) Enqueue(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	t.mu.Lock()
	select {
	case t.queue <- text:
		t.itemGens = append(t.itemGens, t.gen)
	default:
		if t.logger != nil {
			t.logger.Printf("tts queue full, dropping %q", truncate(text, 60))
		}
	}
	t.mu.Unlock()
}

// Stop immediately interrupts any in-flight synthesis or audio playback and
// drains all queued announcements that were scheduled before Stop was called.
func (t *TTS) Stop() {
	t.mu.Lock()
	t.gen++
	t.itemGens = nil
	cancel := t.cancelCur
	stopFn := t.stopCur
	t.cancelCur = nil
	t.stopCur = nil
	for {
		select {
		case <-t.queue:
		default:
			goto drained
		}
	}
drained:
	t.mu.Unlock()

	if stopFn != nil {
		stopFn()
	}
	if cancel != nil {
		cancel()
	}
}

func (t *TTS) QueueLen() int { return len(t.queue) }

func (t *TTS) Status() TTSStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

func (t *TTS) setStatus(engine, errText string) {
	t.mu.Lock()
	t.status = TTSStatus{Engine: engine, Error: errText, At: time.Now().UnixMilli()}
	t.mu.Unlock()
	if t.onStatus != nil {
		t.onStatus()
	}
}

func (t *TTS) beginSpeak() (context.Context, func(), bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.itemGens) == 0 {
		return nil, nil, false
	}
	itemGen := t.itemGens[0]
	t.itemGens = t.itemGens[1:]
	if itemGen != t.gen {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.cancelCur = cancel
	t.stopCur = nil
	cleanup := func() {
		cancel()
		t.mu.Lock()
		if t.gen == itemGen {
			t.cancelCur = nil
			t.stopCur = nil
		}
		t.mu.Unlock()
	}
	return ctx, cleanup, true
}

func (t *TTS) registerStop(ctx context.Context, stopFn func()) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if ctx.Err() != nil {
		return false
	}
	t.stopCur = stopFn
	return true
}

func (t *TTS) clearStop() {
	t.mu.Lock()
	t.stopCur = nil
	t.mu.Unlock()
}

func (t *TTS) speak(text string) {
	cfg := t.getConfig()
	ctx, cleanup, ok := t.beginSpeak()
	if !ok {
		return
	}
	defer cleanup()
	if math.Round(cfg.Volume) <= 0 {
		return
	}

	if t.speakHook != nil {
		err := t.speakHook(ctx, text, cfg)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		if err != nil {
			if t.logger != nil {
				t.logger.Printf("speech failed: %v", err)
			}
			t.setStatus("", truncate(err.Error(), 300))
			return
		}
		t.setStatus("hook", "")
		return
	}

	var err error
	switch cfg.Engine {
	case "sapi":
		err = t.localSpeak(ctx, text, cfg)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		if err == nil {
			t.setStatus(localEngineName(), "")
			return
		}
	case "edge":
		err = t.edgeSpeak(ctx, text, cfg)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		if err == nil {
			t.setStatus("edge", "")
			return
		}
	default:
		err = t.edgeSpeak(ctx, text, cfg)
		if errors.Is(err, context.Canceled) || ctx.Err() != nil {
			return
		}
		if err == nil {
			t.setStatus("edge", "")
			return
		}
		fallbackErr := t.localSpeak(ctx, text, cfg)
		if errors.Is(fallbackErr, context.Canceled) || ctx.Err() != nil {
			return
		}
		if fallbackErr == nil {
			t.setStatus(localEngineName(), truncate(err.Error(), 200))
			return
		}
		err = fmt.Errorf("edge: %v; local: %v", err, fallbackErr)
	}
	if t.logger != nil {
		t.logger.Printf("speech failed: %v", err)
	}
	t.setStatus("", truncate(err.Error(), 300))
}

func (t *TTS) edgeSpeak(ctx context.Context, text string, cfg Config) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	rate := fmt.Sprintf("%+d%%", int(math.Round(cfg.Rate*10)))
	voice := cfg.Voice
	if voice == "" {
		voice = "zh-CN-XiaoxiaoNeural"
	}
	c, err := edge_tts.NewCommunicate(
		text,
		edge_tts.SetVoice(voice),
		edge_tts.SetOutputFormat(edge_tts.OutputFormatMP3HQ),
		edge_tts.SetRate(rate),
	)
	if err != nil {
		return err
	}

	type streamResult struct {
		data []byte
		err  error
	}
	streamCh := make(chan streamResult, 1)
	go func() {
		data, sErr := c.Stream()
		streamCh <- streamResult{data: data, err: sErr}
	}()

	var data []byte
	select {
	case <-ctx.Done():
		return ctx.Err()
	case res := <-streamCh:
		if res.err != nil {
			return res.err
		}
		data = res.data
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(data) == 0 {
		return errors.New("edge returned empty audio")
	}
	sound, err := audio.DecodeSound(data)
	if err != nil {
		return fmt.Errorf("decode mp3: %w", err)
	}
	player := sound.NewPlayer().SetVolume(math.Max(0, math.Min(1, cfg.Volume/100)))
	done := make(chan struct{})
	var once sync.Once
	player.OnEnd(func() { once.Do(func() { close(done) }) })
	if !t.registerStop(ctx, func() {
		player.Stop()
		once.Do(func() { close(done) })
	}) {
		return ctx.Err()
	}
	defer t.clearStop()

	player.Play()
	select {
	case <-done:
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return nil
	case <-ctx.Done():
		player.Stop()
		return ctx.Err()
	case <-time.After(60 * time.Second):
		player.Stop()
		return errors.New("playback timed out")
	}
}

func localEngineName() string {
	switch runtime.GOOS {
	case "windows":
		return "sapi"
	case "darwin":
		return "say"
	default:
		return "espeak"
	}
}

func (t *TTS) localSpeak(ctx context.Context, text string, cfg Config) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	volume := int(math.Round(cfg.Volume))
	rate := int(math.Round(cfg.Rate))
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		script := fmt.Sprintf(`$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Speech; [Console]::InputEncoding=New-Object System.Text.UTF8Encoding $false; $text=[Console]::In.ReadToEnd(); $s=New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.Volume=[Math]::Max(0,[Math]::Min(100,%d)); $s.Rate=[Math]::Max(-10,[Math]::Min(10,%d)); try { $s.SelectVoice('%s') } catch {}; $s.Speak($text); $s.Dispose()`, volume, rate, strings.ReplaceAll(cfg.SapiVoice, "'", "''"))
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
		cmd.Stdin = strings.NewReader(text)
		hideWindow(cmd)
	case "darwin":
		voice := cfg.MacVoice
		if voice == "" {
			voice = "Ting-Ting"
		}
		speed := 175 + rate*10
		cmd = exec.CommandContext(ctx, "say", "-v", voice, "-r", strconv.Itoa(speed), text)
	default:
		bin, err := exec.LookPath("espeak-ng")
		if err != nil {
			bin, err = exec.LookPath("espeak")
		}
		if err != nil {
			return errors.New("no local speech engine found")
		}
		cmd = exec.CommandContext(ctx, bin, "-s", strconv.Itoa(175+rate*10), "-a", strconv.Itoa(volume), text)
	}
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}
