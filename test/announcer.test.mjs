import assert from "node:assert/strict";
import test from "node:test";
import { Announcer } from "../src/announcer.mjs";
import { DEFAULT_CONFIG } from "../src/config.mjs";

function makeHarness() {
  const spoken = [];
  const skipped = [];
  const store = {
    seen: new Set(),
    isDuplicate(key) {
      if (this.seen.has(key)) return true;
      this.seen.add(key);
      return false;
    },
    startSession() {},
    touchSession() {},
    durationFor() {
      return 90000;
    },
  };
  const queue = {
    push(text, meta) {
      spoken.push({ text, meta });
    },
  };
  const announcer = new Announcer({
    getConfig: () => ({ ...DEFAULT_CONFIG, coalesceMs: 20 }),
    store,
    queue,
    logger: { error() {}, info() {}, warn() {} },
  });
  announcer.on("skipped", ({ reason }) => skipped.push(reason));
  return { announcer, spoken, skipped };
}

function event(overrides = {}) {
  return {
    agent: "codex",
    distro: "",
    event: "Stop",
    kind: "turn_end",
    state: "completed",
    sessionId: "s1",
    turnId: "t1",
    project: "z1x-app",
    message: "修好了登录跳转。",
    durationMs: 90000,
    ts: Date.now(),
    ...overrides,
  };
}

test("two events inside the window are spoken once", async () => {
  const { announcer, spoken } = makeHarness();
  announcer.submit(event({ agent: "codex", project: "z1x-app" }));
  announcer.submit(event({ agent: "claude", project: "medx-skills", sessionId: "s2", turnId: "t2" }));
  await new Promise((resolve) => setTimeout(resolve, 400));
  assert.equal(spoken.length, 1);
  assert.match(spoken[0].text, /Codex/);
  assert.match(spoken[0].text, /Claude/);
});

test("duplicate turn events are not spoken twice", async () => {
  const { announcer, spoken } = makeHarness();
  announcer.submit(event());
  announcer.submit(event());
  await new Promise((resolve) => setTimeout(resolve, 400));
  assert.equal(spoken.length, 1);
});

test("session start is recorded but never spoken", () => {
  const { announcer, spoken } = makeHarness();
  const result = announcer.submit(event({ kind: "session_start", sessionId: "s3" }));
  assert.equal(result.reason, "session-start");
  assert.equal(spoken.length, 0);
});
