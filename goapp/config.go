package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type SummaryConfig struct {
	Mode      string `json:"mode"`
	APIKey    string `json:"apiKey"`
	BaseURL   string `json:"baseUrl"`
	Model     string `json:"model"`
	MaxChars  int    `json:"maxChars"`
	TimeoutMs int    `json:"timeoutMs"`
}

type NotifyConfig struct {
	Completed bool `json:"completed"`
	Blocked   bool `json:"blocked"`
	Error     bool `json:"error"`
}

type QuietConfig struct {
	Enabled bool   `json:"enabled"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type Config struct {
	Enabled        bool              `json:"enabled"`
	PausedUntil    int64             `json:"pausedUntil"`
	Volume         float64           `json:"volume"`
	Rate           float64           `json:"rate"`
	Engine         string            `json:"engine"`
	Voice          string            `json:"voice"`
	SapiVoice      string            `json:"sapiVoice"`
	MacVoice       string            `json:"macVoice"`
	Verbosity      string            `json:"verbosity"`
	Trigger        string            `json:"trigger"`
	MinDurationSec float64           `json:"minDurationSec"`
	CoalesceMs     int               `json:"coalesceMs"`
	MaxChars       int               `json:"maxChars"`
	Summary        SummaryConfig     `json:"summary"`
	Notify         NotifyConfig      `json:"notify"`
	QuietHours     QuietConfig       `json:"quietHours"`
	ProjectAliases map[string]string `json:"projectAliases"`
}

var configMu sync.Mutex

func defaultConfig() Config {
	return Config{
		Enabled:        true,
		Volume:         70,
		Rate:           5,
		Engine:         "auto",
		Voice:          "zh-CN-XiaoxiaoNeural",
		SapiVoice:      "Microsoft Huihui Desktop",
		MacVoice:       "Ting-Ting",
		Verbosity:      "standard",
		Trigger:        "every_turn",
		MinDurationSec: 20,
		CoalesceMs:     2500,
		MaxChars:       120,
		Summary: SummaryConfig{
			Mode:      "deepseek",
			BaseURL:   "https://api.deepseek.com",
			Model:     "deepseek-flash",
			MaxChars:  36,
			TimeoutMs: 8000,
		},
		Notify:         NotifyConfig{Completed: true, Blocked: true, Error: true},
		QuietHours:     QuietConfig{Start: "23:00", End: "08:00"},
		ProjectAliases: map[string]string{},
	}
}

func dataDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".agent-voice-notify")
}

func ensureDataDir() error {
	if err := os.MkdirAll(filepath.Join(dataDir(), "log"), 0o755); err != nil {
		return err
	}
	return os.MkdirAll(filepath.Join(dataDir(), "tmp"), 0o755)
}

func configPath() string { return filepath.Join(dataDir(), "config.json") }

func loadConfig() Config {
	configMu.Lock()
	defer configMu.Unlock()
	cfg := defaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	if cfg.Summary.BaseURL == "" {
		cfg.Summary.BaseURL = "https://api.deepseek.com"
	}
	if cfg.Summary.Model == "" {
		cfg.Summary.Model = "deepseek-flash"
	}
	if cfg.Summary.MaxChars <= 0 {
		cfg.Summary.MaxChars = 36
	}
	if cfg.Summary.TimeoutMs <= 0 {
		cfg.Summary.TimeoutMs = 8000
	}
	if cfg.ProjectAliases == nil {
		cfg.ProjectAliases = map[string]string{}
	}
	return cfg
}

func saveConfig(cfg Config) error {
	configMu.Lock()
	defer configMu.Unlock()
	if err := ensureDataDir(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}

func paused(cfg Config) bool {
	return cfg.PausedUntil > time.Now().UnixMilli()
}
