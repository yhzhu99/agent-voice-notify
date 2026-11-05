import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_CONFIG } from "../src/config.mjs";
import { decide, inQuietHours } from "../src/policy.mjs";

const event = {
  agent: "codex",
  distro: "",
  kind: "turn_end",
  state: "completed",
  durationMs: 120000,
};

const store = { isDuplicate: () => false };

function at(hour, minute = 0) {
  return new Date(2026, 0, 15, hour, minute, 0).getTime();
}

test("quiet hours wrap around midnight", () => {
  const config = { ...DEFAULT_CONFIG, quietHours: { enabled: true, start: "23:00", end: "08:00" } };
  assert.equal(inQuietHours(config, new Date(at(2))), true);
  assert.equal(inQuietHours(config, new Date(at(12))), false);
  assert.equal(inQuietHours(config, new Date(at(23, 30))), true);
});

test("disabled notifications are rejected", () => {
  assert.equal(decide(event, { ...DEFAULT_CONFIG, enabled: false }, store, at(12)).ok, false);
});

test("paused notifications are rejected", () => {
  const config = { ...DEFAULT_CONFIG, pausedUntil: at(13) };
  assert.equal(decide(event, config, store, at(12)).ok, false);
});

test("agent toggles are honoured", () => {
  const config = { ...DEFAULT_CONFIG, agents: { codex: false } };
  assert.equal(decide(event, config, store, at(12)).reason, "agent-disabled");
});

test("long task mode filters short turns", () => {
  const config = { ...DEFAULT_CONFIG, trigger: "long_task", minDurationSec: 60 };
  assert.equal(decide({ ...event, durationMs: 10000 }, config, store, at(12)).reason, "too-short");
  assert.equal(decide({ ...event, durationMs: 90000 }, config, store, at(12)).ok, true);
});

test("subagents are skipped unless explicitly enabled", () => {
  const subagent = { ...event, kind: "subagent_end" };
  assert.equal(decide(subagent, DEFAULT_CONFIG, store, at(12)).reason, "subagent");
  assert.equal(decide(subagent, { ...DEFAULT_CONFIG, announceSubagents: true }, store, at(12)).ok, true);
});
