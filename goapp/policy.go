package main

import (
	"fmt"
	"time"
)

func clockMinutes(value string) (int, bool) {
	var h, m int
	if _, err := fmt.Sscanf(value, "%d:%d", &h, &m); err != nil {
		return 0, false
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}

func inQuietHours(cfg Config, now time.Time) bool {
	if !cfg.QuietHours.Enabled {
		return false
	}
	start, ok1 := clockMinutes(cfg.QuietHours.Start)
	end, ok2 := clockMinutes(cfg.QuietHours.End)
	if !ok1 || !ok2 || start == end {
		return false
	}
	current := now.Hour()*60 + now.Minute()
	if start < end {
		return current >= start && current < end
	}
	return current >= start || current < end
}

func notifyState(cfg Config, state string) bool {
	switch state {
	case "completed":
		return cfg.Notify.Completed
	case "blocked":
		return cfg.Notify.Blocked
	case "error":
		return cfg.Notify.Error
	}
	return true
}

func ShouldSpeak(event Event, cfg Config, now time.Time) (bool, string) {
	if !cfg.Enabled {
		return false, "disabled"
	}
	if paused(cfg) {
		return false, "paused"
	}
	if event.Kind == "session_start" || event.Kind == "session_end" || event.Kind == "turn_start" || event.Kind == "turn_end_silent" {
		return false, "session-boundary"
	}
	if event.Kind == "subagent_end" {
		return false, "subagent"
	}
	if !notifyState(cfg, event.State) {
		return false, "state-" + event.State + "-disabled"
	}
	if inQuietHours(cfg, now) {
		return false, "quiet-hours"
	}
	threshold := int64(cfg.MinDurationSec * 1000)
	if cfg.Trigger == "long_task" && event.DurationMs > 0 && event.DurationMs < threshold {
		return false, "too-short"
	}
	if cfg.Trigger == "completion_only" && event.State == "completed" && event.DurationMs > 0 && event.DurationMs < threshold {
		return false, "too-short"
	}
	return true, ""
}
