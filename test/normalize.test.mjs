import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { normalizeHookEvent, readTurnStart } from "../src/normalize.mjs";

function tempProject() {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "avn-project-"));
  fs.mkdirSync(path.join(root, ".git"));
  fs.mkdirSync(path.join(root, "src"));
  return root;
}

test("codex stop payload keeps the session, turn, project and message", () => {
  const root = tempProject();
  const event = normalizeHookEvent(
    "codex",
    {
      hook_event_name: "Stop",
      session_id: "session-1",
      turn_id: "turn-1",
      cwd: path.join(root, "src"),
      last_assistant_message: "修好了登录跳转，并补了回归测试。",
    },
    {},
  );

  assert.equal(event.kind, "turn_end");
  assert.equal(event.state, "completed");
  assert.equal(event.project, path.basename(root));
  assert.equal(event.sessionId, "session-1");
  assert.equal(event.turnId, "turn-1");
  assert.match(event.message, /登录跳转/);
});

test("a trailing question is classified as blocked", () => {
  const event = normalizeHookEvent("claude", {
    hook_event_name: "Stop",
    session_id: "s",
    cwd: os.tmpdir(),
    last_assistant_message: "要我继续改测试吗？",
  });
  assert.equal(event.state, "blocked");
});

test("stop_hook_active is skipped to avoid duplicate announcements", () => {
  const event = normalizeHookEvent("claude", {
    hook_event_name: "Stop",
    stop_hook_active: true,
    session_id: "s",
  });
  assert.deepEqual(event, { skip: true, reason: "stop_hook_active" });
});

test("gemini prompt_response objects are reduced to text", () => {
  const event = normalizeHookEvent("gemini", {
    hook_event_name: "AfterAgent",
    session_id: "g",
    cwd: os.tmpdir(),
    prompt_response: { text: "已更新配置并验证。" },
  });
  assert.equal(event.message, "已更新配置并验证。");
});

test("copilot agentStop falls back to the transcript tail", () => {
  const root = tempProject();
  const transcript = path.join(root, "transcript.jsonl");
  fs.writeFileSync(
    transcript,
    `${JSON.stringify({ type: "user", message: { role: "user", content: "go" } })}\n` +
      `${JSON.stringify({
        type: "assistant",
        message: { role: "assistant", content: [{ type: "text", text: "完成了迁移脚本。" }] },
      })}\n`,
  );

  const event = normalizeHookEvent("copilot", {
    hook_event_name: "agentStop",
    sessionId: "c",
    cwd: root,
    transcriptPath: transcript,
  });
  assert.equal(event.message, "完成了迁移脚本。");
  assert.equal(event.project, path.basename(root));
});

test("turn duration starts at the matching task_started, not the session start", () => {
  const root = tempProject();
  const transcript = path.join(root, "rollout.jsonl");
  const sessionStart = Date.parse("2026-01-01T00:00:00Z");
  const turnStart = Date.parse("2026-01-01T00:05:00Z");
  fs.writeFileSync(
    transcript,
    `${JSON.stringify({ timestamp: new Date(sessionStart).toISOString(), type: "session_meta" })}\n` +
      `${JSON.stringify({ timestamp: new Date(sessionStart + 1000).toISOString(), type: "event_msg", payload: { type: "task_started", turn_attribution: { turn_id: "other" } } })}\n` +
      `${JSON.stringify({ timestamp: new Date(turnStart).toISOString(), type: "event_msg", payload: { type: "task_started", turn_attribution: { turn_id: "turn-1" } } })}\n` +
      `${JSON.stringify({ timestamp: new Date(turnStart + 3000).toISOString(), type: "event_msg", payload: { type: "task_complete", last_agent_message: "完成。" } })}\n`,
  );
  assert.equal(readTurnStart(transcript, "", "turn-1"), turnStart);
});

test("agy Stop maps ids and never uses the prompt as the result", () => {
  const root = tempProject();
  const transcript = path.join(root, "agy-transcript.jsonl");
  fs.writeFileSync(
    transcript,
    `${JSON.stringify({
      source: "MODEL",
      type: "GENERIC",
      status: "DONE",
      content: "已修复登录跳转，并补了 3 个回归测试。",
    })}\n`,
  );
  const event = normalizeHookEvent(
    "agy",
    {
      conversationId: "agy-session",
      executionNum: 42,
      workspacePaths: [root],
      transcriptPath: transcript,
      terminationReason: "NO_TOOL_CALL",
      fullyIdle: true,
      lastUserInput: "请修复登录",
    },
    { distro: "Ubuntu" },
  );
  assert.equal(event.sessionId, "agy-session");
  assert.equal(event.turnId, "42");
  assert.equal(event.project, path.basename(root));
  assert.equal(event.message, "");
  assert.match(event.excerpt, /已修复登录跳转/);
  assert.doesNotMatch(event.excerpt, /请修复登录/);
  assert.equal(event.state, "completed");
});

test("agy waits for background tasks and skips user cancellation", () => {
  assert.deepEqual(
    normalizeHookEvent("agy", { fullyIdle: false }, { distro: "Ubuntu" }),
    { skip: true, reason: "background-tasks-running" },
  );
  assert.deepEqual(
    normalizeHookEvent("agy", { terminationReason: "USER_CANCELED", fullyIdle: true }, { distro: "Ubuntu" }),
    { skip: true, reason: "user-canceled" },
  );
});

test("agy termination errors are announced as errors", () => {
  const event = normalizeHookEvent(
    "agy",
    { terminationReason: "ERROR", error: "boom", fullyIdle: true },
    { distro: "Ubuntu" },
  );
  assert.equal(event.state, "error");
});

test("omp session_stop is treated as a completed turn", () => {
  const root = tempProject();
  const event = normalizeHookEvent("omp", {
    hook_event_name: "session_stop",
    session_id: "o",
    turn_id: "t",
    cwd: root,
    last_assistant_message: "改完了。",
  });
  assert.equal(event.kind, "turn_end");
  assert.equal(event.project, path.basename(root));
});
