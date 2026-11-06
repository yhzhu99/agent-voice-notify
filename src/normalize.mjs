import fs from "node:fs";
import path from "node:path";
import { detectProject, firstString, isQuestion, readTail, toWindowsPath } from "./util.mjs";

function textFromNode(node) {
  if (!node) return "";
  if (typeof node === "string") return node;
  if (typeof node.text === "string") return node.text;
  if (typeof node.message === "string") return node.message;
  if (typeof node.content === "string") return node.content;
  if (Array.isArray(node.content)) {
    return node.content
      .map((part) => (typeof part === "string" ? part : textFromNode(part)))
      .filter(Boolean)
      .join("\n");
  }
  if (Array.isArray(node.parts)) {
    return node.parts.map((part) => textFromNode(part)).filter(Boolean).join("\n");
  }
  return "";
}

function assistantTextFromObject(object) {
  if (!object || typeof object !== "object") return "";
  const payload = object.payload && typeof object.payload === "object" ? object.payload : object;
  const role = object.role || object.message?.role || payload.role;
  const type = object.type || payload.type;

  if (type === "task_complete" && typeof payload.last_agent_message === "string") {
    return payload.last_agent_message;
  }
  if (type === "agent_message" && typeof payload.message === "string") return payload.message;
  if (role === "assistant" || type === "assistant") {
    return textFromNode(object.message || object) || textFromNode(payload);
  }
  if (role === "model" || type === "gemini") {
    return textFromNode(object) || textFromNode(payload);
  }
  return "";
}

function lastAssistantFromJsonl(text) {
  const lines = text.split(/\r?\n/u);
  for (let index = lines.length - 1; index >= 0; index -= 1) {
    const line = lines[index].trim();
    if (!line) continue;
    try {
      const textValue = assistantTextFromObject(JSON.parse(line));
      if (textValue.trim()) return textValue.trim();
    } catch {
      // Partial first line or a non-JSON log line.
    }
  }
  return "";
}

function lastAssistantFromJson(text) {
  try {
    const data = JSON.parse(text);
    const messages = data.messages || data.history || data.conversation || [];
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      const textValue = assistantTextFromObject(messages[index]);
      if (textValue.trim()) return textValue.trim();
    }
  } catch {
    // Not a complete JSON document.
  }
  return "";
}

function parseTimestamp(value) {
  if (typeof value === "number") return value < 1e12 ? value * 1000 : value;
  const timestamp = Date.parse(value);
  return Number.isFinite(timestamp) ? timestamp : 0;
}

function firstTimestamp(readable) {
  try {
    const descriptor = fs.openSync(readable, "r");
    try {
      const buffer = Buffer.alloc(8192);
      const bytes = fs.readSync(descriptor, buffer, 0, buffer.length, 0);
      const firstLine = buffer.subarray(0, bytes).toString("utf8").split(/\r?\n/u)[0];
      const parsed = JSON.parse(firstLine);
      return parseTimestamp(
        parsed.timestamp ?? parsed.ts ?? parsed.time ?? parsed.created_at ?? parsed.createdAt,
      );
    } finally {
      fs.closeSync(descriptor);
    }
  } catch {
    return 0;
  }
}

function isUserPrompt(object) {
  if (object.source === "USER_EXPLICIT" && object.type === "USER_INPUT") return true;
  const payload = object.payload || object;
  const role = object.message?.role || object.role || payload.role;
  if (role !== "user") return false;
  const content = object.message?.content ?? payload.content;
  if (Array.isArray(content)) return content.some((part) => part?.type === "text" && part.text);
  return typeof content === "string" && content.trim().length > 0;
}

export function readTurnStart(transcriptPath, distro, turnId = "") {
  if (!transcriptPath) return 0;
  const readable = toWindowsPath(transcriptPath, distro);
  const tail = readTail(readable, 2 * 1024 * 1024);
  if (tail) {
    const lines = tail.split(/\r?\n/u);
    for (let index = lines.length - 1; index >= 0; index -= 1) {
      let object;
      try {
        object = JSON.parse(lines[index]);
      } catch {
        continue;
      }
      const payload = object.payload || object;
      const timestamp = parseTimestamp(
        object.timestamp ?? object.ts ?? object.time ?? object.created_at ?? object.createdAt,
      );
      if (payload.type === "task_started") {
        const attribution = payload.turn_attribution || {};
        if (!turnId || attribution.turn_id === turnId) return timestamp;
      }
      if (isUserPrompt(object)) return timestamp;
    }
  }
  return firstTimestamp(readable);
}

export function readTranscriptExcerpt(transcriptPath, distro, maxLines = 40) {
  if (!transcriptPath) return "";
  const readable = toWindowsPath(transcriptPath, distro);
  const tail = readTail(readable, 512 * 1024);
  if (!tail.trim()) return "";
  const lines = tail.split(/\r?\n/u).filter(Boolean).slice(-maxLines);
  const parts = [];
  for (const line of lines) {
    try {
      const object = JSON.parse(line);
      const text = textFromNode(object.payload || object) || textFromNode(object);
      if (text.trim()) parts.push(text.trim().slice(0, 800));
    } catch {
      // Skip partial or non-JSON lines.
    }
  }
  return parts.join("\n").slice(0, 5000);
}

export function readTranscriptMessage(transcriptPath, distro) {
  if (!transcriptPath) return "";
  const readable = toWindowsPath(transcriptPath, distro);
  const tail = readTail(readable);
  if (!tail.trim()) return "";
  const extension = path.win32.extname(readable).toLowerCase();
  if (extension === ".json") {
    return lastAssistantFromJson(tail) || lastAssistantFromJsonl(tail);
  }
  return lastAssistantFromJsonl(tail);
}

function classifyKind(eventName, payload) {
  const name = String(eventName || "").toLowerCase().replace(/[_\-\s]/gu, "");
  if (payload.terminationReason === "ERROR") return "error";
  if (typeof payload.error === "string" && payload.error.trim()) return "error";
  if (name.includes("subagent")) return "subagent_end";
  if (name.includes("error") || name.includes("failed") || name.includes("failure")) return "error";
  if (
    name.includes("permission") ||
    name.includes("notification") ||
    name.includes("blocked") ||
    name.includes("waiting")
  ) {
    return "blocked";
  }
  if (name.includes("sessionstart")) return "session_start";
  if (name.includes("sessionend")) return "session_end";
  if (
    name.includes("stop") ||
    name.includes("afteragent") ||
    name.includes("turnend") ||
    name.includes("agentend") ||
    name.includes("idle") ||
    name.includes("complete") ||
    name.includes("done")
  ) {
    return "turn_end";
  }
  if (payload?.last_assistant_message || payload?.prompt_response) return "turn_end";
  return "turn_end";
}

export function normalizeHookEvent(agent, rawPayload, options = {}) {
  const raw = rawPayload && typeof rawPayload === "object" ? rawPayload : {};
  const payload = raw.payload && typeof raw.payload === "object" && !raw.session_id && !raw.cwd
    ? raw.payload
    : raw;

  if (payload.stop_hook_active === true) {
    return { skip: true, reason: "stop_hook_active" };
  }
  if (payload.fullyIdle === false) {
    return { skip: true, reason: "background-tasks-running" };
  }
  if (payload.terminationReason === "USER_CANCELED") {
    return { skip: true, reason: "user-canceled" };
  }

  const eventName =
    options.event ||
    firstString(
      payload.hook_event_name,
      payload.event_name,
      payload.eventName,
      payload.event,
      payload.type,
    );
  const kind = classifyKind(eventName, payload);
  const sessionId = firstString(
    payload.session_id,
    payload.sessionId,
    payload.thread_id,
    payload.threadId,
    payload.conversation_id,
    payload.conversationId,
  );
  const turnId = firstString(
    payload.turn_id,
    payload.turnId,
    payload.message_id,
    payload.messageId,
    payload.response_id,
    payload.responseId,
    payload.request_id,
    payload.generation_id,
    payload.executionNum,
  );
  const cwd = firstString(
    payload.cwd,
    payload.workspace,
    payload.workspace_path,
    payload.working_directory,
    payload.project_path,
    payload.projectPath,
    payload.root,
    Array.isArray(payload.workspacePaths) ? payload.workspacePaths[0] : "",
    options.cwd,
    process.cwd(),
  );
  const transcriptPath = firstString(
    payload.transcript_path,
    payload.transcriptPath,
    payload.transcript,
  );

  const rawMessage =
    payload.last_assistant_message ??
    payload.lastAssistantMessage ??
    payload.assistant_message ??
    payload.prompt_response ??
    payload.response ??
    payload.message ??
    payload.text ??
    payload.notification?.message;
  let message = typeof rawMessage === "string" ? rawMessage.trim() : textFromNode(rawMessage);
  let excerpt = "";
  if (!message && transcriptPath) {
    message = readTranscriptMessage(transcriptPath, options.distro);
    if (!message) excerpt = readTranscriptExcerpt(transcriptPath, options.distro);
  }

  const state =
    kind === "error"
      ? "error"
      : agent === "agy"
        ? "completed"
        : isQuestion(message)
          ? "blocked"
          : "completed";
  const project = detectProject(cwd, {
    distro: options.distro,
    aliases: options.aliases || {},
  });
  const startedAt = readTurnStart(transcriptPath, options.distro, turnId);
  const durationMs = startedAt > 0 ? Math.max(0, Date.now() - startedAt) : 0;

  return {
    agent,
    distro: options.distro || "",
    event: eventName || "turn_end",
    kind,
    state,
    sessionId,
    turnId,
    cwd,
    project,
    transcriptPath,
    message,
    excerpt,
    durationMs,
    ts: Date.now(),
    raw: options.keepRaw ? raw : undefined,
  };
}

export function dedupeKey(event) {
  const turn = event.turnId || `${Math.floor(event.ts / 60000)}|${event.message.slice(0, 80)}`;
  return `${event.agent}|${event.distro}|${event.sessionId}|${turn}|${event.state}`;
}
