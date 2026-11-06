import assert from "node:assert/strict";
import test from "node:test";
import { cleanSummary, summarizeWithDeepSeek } from "../src/summarize.mjs";

test("summary cleanup strips prefixes, quotes and markdown", () => {
  assert.equal(cleanSummary("摘要：**修好了登录跳转**。"), "修好了登录跳转。");
  assert.equal(cleanSummary("“已补 3 个回归测试”"), "已补 3 个回归测试。");
});

test("summary cleanup enforces the character budget", () => {
  const cleaned = cleanSummary("这是一段非常长的摘要，用来确认长度会被截断到预算以内，不会整段播报出来。", 12);
  assert.ok([...cleaned].length <= 13, cleaned);
});

test("missing API key disables remote summarization", async () => {
  const result = await summarizeWithDeepSeek(
    { agent: "codex", project: "demo", message: "done", excerpt: "" },
    { summary: { mode: "deepseek", apiKey: "" } },
  );
  assert.equal(result, "");
});
