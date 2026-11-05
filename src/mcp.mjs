import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StreamableHTTPServerTransport } from "@modelcontextprotocol/sdk/server/streamableHttp.js";
import { z } from "zod";

function sendJsonRpcError(response, status, message) {
  const body = JSON.stringify({
    jsonrpc: "2.0",
    error: { code: -32603, message },
    id: null,
  });
  response.writeHead(status, { "content-type": "application/json; charset=utf-8" });
  response.end(body);
}

function readBody(request, limit = 1024 * 1024) {
  return new Promise((resolve, reject) => {
    let size = 0;
    const chunks = [];
    request.on("data", (chunk) => {
      size += chunk.length;
      if (size > limit) {
        reject(new Error("body too large"));
        request.destroy();
        return;
      }
      chunks.push(chunk);
    });
    request.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")));
    request.on("error", reject);
  });
}

function result(value) {
  return { content: [{ type: "text", text: typeof value === "string" ? value : JSON.stringify(value, null, 2) }] };
}

function failure(message) {
  return { isError: true, content: [{ type: "text", text: message }] };
}

export async function handleMcpRequest(request, response, ctx) {
  if (request.method !== "POST") {
    sendJsonRpcError(response, 405, "Method not allowed. Use POST for stateless MCP.");
    return;
  }

  let parsed;
  try {
    parsed = JSON.parse((await readBody(request)) || "{}");
  } catch (error) {
    sendJsonRpcError(response, 400, `Invalid JSON: ${error.message}`);
    return;
  }

  const server = new McpServer({ name: "agent-voice-notify", version: "0.1.0" });

  server.tool(
    "notify",
    "Speak a short message on the local audio output. Use only when the user asked for a voice notification; turn-end announcements are automatic.",
    {
      text: z.string().describe("Text to speak, in the user's language."),
      agent: z.string().optional().describe("Agent name for the history entry."),
      project: z.string().optional().describe("Project name for the history entry."),
    },
    async ({ text, agent, project }) => {
      const config = ctx.getConfig();
      if (!config.enabled) return failure("notifications are disabled in the Agent Voice Notify console");
      if (config.pausedUntil > Date.now()) return failure("notifications are paused");
      const clean = String(text || "").trim();
      if (!clean) return failure("text is required");
      ctx.queue.push(clean, { mcp: true });
      ctx.store.append({
        agent: String(agent || "mcp"),
        project: String(project || ""),
        kind: "manual",
        state: "completed",
        message: clean,
        text: clean,
        speech: "queued",
      });
      return result({ ok: true, queued: clean });
    },
  );

  server.tool("status", "Show the daemon configuration, queue depth and last speech engine.", {}, async () => {
    const config = ctx.getConfig();
    return result({
      enabled: config.enabled,
      pausedUntil: config.pausedUntil,
      verbosity: config.verbosity,
      trigger: config.trigger,
      volume: config.volume,
      rate: config.rate,
      engine: config.engine,
      voice: config.voice,
      ...ctx.status(),
    });
  });

  server.tool(
    "pause",
    "Pause automatic voice notifications for a number of minutes.",
    { minutes: z.number().min(1).max(1440).optional() },
    async ({ minutes }) => {
      const duration = Number(minutes || 30);
      const config = ctx.updateConfig({ pausedUntil: Date.now() + duration * 60000 });
      return result({ ok: true, pausedUntil: config.pausedUntil });
    },
  );

  server.tool("resume", "Resume automatic voice notifications.", {}, async () => {
    ctx.updateConfig({ pausedUntil: 0 });
    return result({ ok: true, paused: false });
  });

  try {
    const transport = new StreamableHTTPServerTransport({
      sessionIdGenerator: undefined,
      enableJsonResponse: true,
    });
    await server.connect(transport);
    await transport.handleRequest(request, response, parsed);
    response.on("close", () => {
      void transport.close();
      void server.close();
    });
  } catch (error) {
    if (!response.headersSent) sendJsonRpcError(response, 500, error.message);
  }
}
