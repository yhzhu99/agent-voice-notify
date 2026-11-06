import { agentLabel } from "./config.mjs";
import { formatDuration } from "./util.mjs";

export function cleanForSpeech(text) {
  let value = String(text || "");
  value = value.replace(/```[\s\S]*?```/gu, " ");
  value = value.replace(/~~~[\s\S]*?~~~/gu, " ");
  value = value.replace(/`([^`]*)`/gu, "$1");
  value = value.replace(/!\[[^\]]*\]\([^)]*\)/gu, " ");
  value = value.replace(/\[([^\]]*)\]\([^)]*\)/gu, "$1");
  value = value.replace(/https?:\/\/\S+/gu, " ");
  value = value.replace(/<[^>]+>/gu, " ");
  value = value.replace(/^\s{0,3}#{1,6}\s*/gmu, "");
  value = value.replace(/^\s*[-*+]\s+/gmu, "");
  value = value.replace(/^\s*\d+[.)]\s+/gmu, "");
  value = value.replace(/[*_~|>]+/gu, " ");
  value = value.replace(/\s+/gu, " ").trim();
  return value;
}

function trimForSpeech(text, maxChars) {
  const limit = Math.max(20, Number(maxChars) || 80);
  if (text.length <= limit) return text;
  const sentence = text.slice(0, limit);
  const boundary = Math.max(
    sentence.lastIndexOf("。"),
    sentence.lastIndexOf("！"),
    sentence.lastIndexOf("？"),
    sentence.lastIndexOf("."),
    sentence.lastIndexOf(";"),
  );
  if (boundary >= limit * 0.5) return sentence.slice(0, boundary + 1);
  return `${sentence.slice(0, limit).replace(/[，,、\s]+$/u, "")}。`;
}

export function summarizeForSpeech(message, maxChars = 80) {
  let clean = cleanForSpeech(message);
  if (!clean) return "";
  clean = clean.replace(/^(?:已完成|完成了|好的|搞定|完成|done|finished)[，,。.!！:：\s]*/iu, "");
  const sentences = clean
    .split(/(?<=[。！？!?；;])\s*/u)
    .map((part) => part.trim())
    .filter(Boolean);
  const preferred = sentences.find((part) => part.length >= 8) || sentences[0] || clean;
  return trimForSpeech(preferred, maxChars);
}

function phraseFor(event) {
  if (event.state === "error") return "出错";
  if (event.state === "blocked") return "等你确认";
  return "完成";
}

export function buildAnnouncement(event, config, summaryOverride = "") {
  const label = agentLabel(event.agent, event.distro);
  const project = event.project || "未知项目";
  const phrase = phraseFor(event);
  const level = config.verbosity || "standard";

  if (level === "minimal") {
    return `${label}，${project}，${phrase}。`;
  }

  const summaryLimit = level === "detailed" ? Math.max(80, config.maxChars || 120) : Math.max(40, Math.min(70, config.maxChars || 60));
  const summary = summaryOverride || summarizeForSpeech(event.message, summaryLimit);
  const duration = level === "detailed" && event.durationMs > 0
    ? `，用时 ${formatDuration(event.durationMs)}`
    : "";

  return `${label}，${project}，${phrase}${duration}。${summary}`.trim();
}

export function buildCombined(events, config, summaries = []) {
  if (events.length === 1) return buildAnnouncement(events[0], config, summaries[0] || "");

  const items = events.map((event, index) => {
    const label = agentLabel(event.agent, event.distro);
    const summary = String(summaries[index] || "").replace(/[。！？!?]$/u, "");
    const tail = summary ? `，${summary}` : "";
    return `${label} 的 ${event.project || "未知项目"}${phraseFor(event)}${tail}`;
  });

  if (events.length <= 3) {
    return `${items.join("；")}。`;
  }

  const agents = [...new Set(events.map((event) => agentLabel(event.agent, event.distro)))];
  const errors = events.filter((event) => event.state === "error").length;
  const suffix = errors ? `，其中 ${errors} 个出错` : "";
  return `${events.length} 个任务结束：${agents.join("、")}${suffix}。`;
}
