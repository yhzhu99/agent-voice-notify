import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_CONFIG } from "../src/config.mjs";
import { buildAnnouncement, buildCombined, cleanForSpeech, summarizeForSpeech } from "../src/summary.mjs";

const baseEvent = {
  agent: "codex",
  distro: "",
  project: "z1x-app",
  state: "completed",
  message: "已完成：修好了登录跳转。另外补了回归测试。",
  durationMs: 125000,
};

test("code blocks and urls are removed before speaking", () => {
  const text = cleanForSpeech("看这里：\n```js\nconst x = 1;\n```\n已完成 **登录** 修复。https://example.com");
  assert.doesNotMatch(text, /const x/);
  assert.doesNotMatch(text, /https?:/);
  assert.match(text, /登录/);
});

test("summary drops the leading completion boilerplate", () => {
  const summary = summarizeForSpeech("已完成：修好了登录跳转。另外补了回归测试。", 80);
  assert.ok(summary.startsWith("修好了登录跳转"));
});

test("minimal verbosity speaks agent, project and state only", () => {
  const text = buildAnnouncement(baseEvent, { ...DEFAULT_CONFIG, verbosity: "minimal" });
  assert.equal(text, "Codex，z1x-app，完成。");
});

test("standard verbosity adds one sentence", () => {
  const text = buildAnnouncement(baseEvent, { ...DEFAULT_CONFIG, verbosity: "standard" });
  assert.match(text, /^Codex，z1x-app，完成。/);
  assert.match(text, /修好了登录跳转/);
  assert.doesNotMatch(text, /用时/);
});

test("detailed verbosity adds the duration", () => {
  const text = buildAnnouncement(baseEvent, { ...DEFAULT_CONFIG, verbosity: "detailed" });
  assert.match(text, /用时 2 分 5 秒/);
});

test("blocked and error states use distinct phrasing", () => {
  const blocked = buildAnnouncement({ ...baseEvent, state: "blocked" }, DEFAULT_CONFIG);
  const error = buildAnnouncement({ ...baseEvent, state: "error" }, DEFAULT_CONFIG);
  assert.match(blocked, /等你确认/);
  assert.match(error, /出错/);
});

test("multiple events within the coalesce window become one sentence", () => {
  const text = buildCombined(
    [
      { ...baseEvent, agent: "codex", project: "z1x-app" },
      { ...baseEvent, agent: "claude", project: "medx-skills" },
    ],
    DEFAULT_CONFIG,
  );
  assert.match(text, /Codex 的 z1x-app完成/);
  assert.match(text, /Claude 的 medx-skills完成/);
});

test("more than three events are summarized by count and agent names", () => {
  const events = [
    { ...baseEvent, agent: "codex" },
    { ...baseEvent, agent: "claude" },
    { ...baseEvent, agent: "gemini" },
    { ...baseEvent, agent: "omp" },
  ];
  const text = buildCombined(events, DEFAULT_CONFIG);
  assert.match(text, /4 个任务结束/);
  assert.match(text, /Codex/);
});
