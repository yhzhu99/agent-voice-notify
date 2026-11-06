import { log } from "./log.mjs";
import { cleanForSpeech } from "./summary.mjs";

function systemPrompt(maxChars) {
  return [
    "你是 coding agent 的任务完成播报器。",
    `根据给出的工作记录，用不超过 ${maxChars} 个汉字总结 agent 实际完成了什么。`,
    "规则：不要复述用户的请求；不要输出 markdown、代码、URL、文件路径列表；不要输出“摘要：”之类的前缀；只输出一句中文摘要。",
  ].join("");
}

export function cleanSummary(text, maxChars = 36) {
  let value = cleanForSpeech(text);
  value = value.replace(/^(?:摘要|总结|简报)[：:\s]*/u, "");
  value = value.replace(/^["“”'‘’]+|["“”'‘’]+$/gu, "");
  value = value.replace(/\s+([，。！？；：,.!?;:])/gu, "$1");
  value = value.replace(/\s+/gu, " ").trim();
  if (value.length > maxChars) {
    const cut = value.slice(0, maxChars);
    const boundary = Math.max(
      cut.lastIndexOf("。"),
      cut.lastIndexOf("；"),
      cut.lastIndexOf("，"),
    );
    value = (boundary >= maxChars * 0.6 ? cut.slice(0, boundary) : cut).replace(/[，,、；;\s]+$/u, "");
  }
  if (value && !/[。！？!?]$/u.test(value)) value += "。";
  return value;
}

export async function summarizeWithDeepSeek(event, config, logger = log) {
  const summary = config.summary || {};
  if (summary.mode === "local") return "";
  const apiKey = summary.apiKey || process.env.DEEPSEEK_API_KEY || "";
  if (!apiKey) return "";

  const material = [event.message, event.excerpt].filter(Boolean).join("\n---\n").slice(0, 6000);
  if (!material.trim()) return "";

  const baseUrl = String(summary.baseUrl || "https://api.deepseek.com").replace(/\/+$/u, "");
  const model = summary.model || "deepseek-flash";
  const maxChars = Number(summary.maxChars) || 36;
  const timeoutMs = Number(summary.timeoutMs) || 8000;

  const response = await fetch(`${baseUrl}/chat/completions`, {
    method: "POST",
    headers: {
      authorization: `Bearer ${apiKey}`,
      "content-type": "application/json",
    },
    body: JSON.stringify({
      model,
      messages: [
        { role: "system", content: systemPrompt(maxChars) },
        {
          role: "user",
          content: `agent: ${event.agent}\n项目: ${event.project}\n工作记录:\n${material}`,
        },
      ],
      max_tokens: 120,
      temperature: 0.2,
    }),
    signal: AbortSignal.timeout(timeoutMs),
  });

  if (!response.ok) {
    const detail = (await response.text()).slice(0, 200);
    throw new Error(`deepseek ${response.status}: ${detail}`);
  }

  const data = await response.json();
  const content = data.choices?.[0]?.message?.content || "";
  return cleanSummary(content, maxChars);
}
