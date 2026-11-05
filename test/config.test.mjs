import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_CONFIG, mergeConfig, sanitizeConfigPatch } from "../src/config.mjs";

test("nested config patches keep untouched keys", () => {
  const merged = mergeConfig(DEFAULT_CONFIG, { quietHours: { enabled: true } });
  assert.equal(merged.quietHours.enabled, true);
  assert.equal(merged.quietHours.start, DEFAULT_CONFIG.quietHours.start);
  assert.equal(merged.enabled, true);
});

test("sanitizeConfigPatch ignores unknown keys and coerces numbers", () => {
  const patch = sanitizeConfigPatch({ volume: "55", nope: true, coalesceMs: "800" });
  assert.deepEqual(patch, { volume: 55, coalesceMs: 800 });
});

test("defaults are not mutated by mergeConfig", () => {
  const before = JSON.stringify(DEFAULT_CONFIG);
  mergeConfig(DEFAULT_CONFIG, { agents: { codex: false } });
  assert.equal(JSON.stringify(DEFAULT_CONFIG), before);
});
