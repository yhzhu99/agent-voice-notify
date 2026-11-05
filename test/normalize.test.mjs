import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import test from "node:test";
import { normalizeHookEvent } from "../src/normalize.mjs";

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
