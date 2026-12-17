package main

import (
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
	status    TTSStatus
	onStatus  func()
	logger    *log.Logger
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
	select {
	case t.queue <- text:
	default:
		t.logger.Printf("tts queue full, dropping %q", truncate(text, 60))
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

func (t *TTS) speak(text string) {
	cfg := t.getConfig()
	if cfg.Volume <= 0 {
		// Still synthesize at volume zero so the user can verify the pipeline.
	}
	var err error
	switch cfg.Engine {
	case "sapi":
		err = t.localSpeak(text, cfg)
		if err == nil {
			t.setStatus(localEngineName(), "")
			return
		}
	case "edge":
		err = t.edgeSpeak(text, cfg)
		if err == nil {
			t.setStatus("edge", "")
			return
		}
	default:
		err = t.edgeSpeak(text, cfg)
		if err == nil {
			t.setStatus("edge", "")
			return
		}
		fallbackErr := t.localSpeak(text, cfg)
		if fallbackErr == nil {
			t.setStatus(localEngineName(), truncate(err.Error(), 200))
			return
		}
		err = fmt.Errorf("edge: %v; local: %v", err, fallbackErr)
	}
	t.logger.Printf("speech failed: %v", err)
	t.setStatus("", truncate(err.Error(), 300))
}

func (t *TTS) edgeSpeak(text string, cfg Config) error {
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
	data, err := c.Stream()
	if err != nil {
		return err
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
	player.Play()
	select {
	case <-done:
		return nil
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

func (t *TTS) localSpeak(text string, cfg Config) error {
	volume := int(math.Round(cfg.Volume))
	rate := int(math.Round(cfg.Rate))
	switch runtime.GOOS {
	case "windows":
		script := fmt.Sprintf(`$ErrorActionPreference='Stop'; Add-Type -AssemblyName System.Speech; [Console]::InputEncoding=New-Object System.Text.UTF8Encoding $false; $text=[Console]::In.ReadToEnd(); $s=New-Object System.Speech.Synthesis.SpeechSynthesizer; $s.Volume=[Math]::Max(0,[Math]::Min(100,%d)); $s.Rate=[Math]::Max(-10,[Math]::Min(10,%d)); try { $s.SelectVoice('%s') } catch {}; $s.Speak($text); $s.Dispose()`, volume, rate, strings.ReplaceAll(cfg.SapiVoice, "'", "''"))
		cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-Command", script)
		cmd.Stdin = strings.NewReader(text)
		hideWindow(cmd)
		return cmd.Run()
	case "darwin":
		voice := cfg.MacVoice
		if voice == "" {
			voice = "Ting-Ting"
		}
		speed := 175 + rate*10
		cmd := exec.Command("say", "-v", voice, "-r", strconv.Itoa(speed), text)
		return cmd.Run()
	default:
		bin, err := exec.LookPath("espeak-ng")
		if err != nil {
			bin, err = exec.LookPath("espeak")
		}
		if err != nil {
			return errors.New("no local speech engine found")
		}
		cmd := exec.Command(bin, "-s", strconv.Itoa(175+rate*10), "-a", strconv.Itoa(volume), text)
		return cmd.Run()
	}
}
