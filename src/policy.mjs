function parseClock(value) {
  const match = /^(\d{1,2}):(\d{2})$/u.exec(String(value || ""));
  if (!match) return null;
  const hours = Number(match[1]);
  const minutes = Number(match[2]);
  if (hours > 23 || minutes > 59) return null;
  return hours * 60 + minutes;
}

export function inQuietHours(config, now = new Date()) {
  const quiet = config.quietHours;
  if (!quiet?.enabled) return false;
  const start = parseClock(quiet.start);
  const end = parseClock(quiet.end);
  if (start === null || end === null || start === end) return false;
  const current = now.getHours() * 60 + now.getMinutes();
  return start < end
    ? current >= start && current < end
    : current >= start || current < end;
}

export function decide(event, config, store, now = Date.now()) {
  if (!config.enabled) return { ok: false, reason: "disabled" };
  if (config.pausedUntil && config.pausedUntil > now) return { ok: false, reason: "paused" };
  if (event.kind === "session_start" || event.kind === "session_end") {
    return { ok: false, reason: "session-boundary" };
  }
  if (event.kind === "subagent_end" && !config.announceSubagents) {
    return { ok: false, reason: "subagent" };
  }
  if (config.agents?.[event.agent] === false) return { ok: false, reason: "agent-disabled" };
  if (config.notify?.[event.state] === false) return { ok: false, reason: `state-${event.state}-disabled` };
  if (inQuietHours(config, new Date(now))) return { ok: false, reason: "quiet-hours" };

  if (config.trigger === "long_task") {
    if (event.durationMs > 0 && event.durationMs < config.minDurationSec * 1000) {
      return { ok: false, reason: "too-short" };
    }
  }
  if (config.trigger === "completion_only") {
    const threshold = config.minDurationSec * 1000;
    if (event.state === "completed" && event.durationMs > 0 && event.durationMs < threshold) {
      return { ok: false, reason: "too-short" };
    }
  }

  return { ok: true };
}
