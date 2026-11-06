import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { URL } from "node:url";
import { Announcer } from "./announcer.mjs";
import { AGENT_LABELS, loadConfig, mergeConfig, sanitizeConfigPatch, saveConfig } from "./config.mjs";
import { log } from "./log.mjs";
import { normalizeHookEvent } from "./normalize.mjs";
import { PID_FILE, WEB_DIR, ensureHome } from "./paths.mjs";
import { SpeechQueue } from "./speech.mjs";
import { Store } from "./store.mjs";
import { Tts } from "./tts.mjs";

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".ico": "image/x-icon",
};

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

function sendJson(response, status, value) {
  const body = JSON.stringify(value);
  response.writeHead(status, {
    "content-type": "application/json; charset=utf-8",
    "cache-control": "no-store",
    "content-length": Buffer.byteLength(body),
  });
  response.end(body);
}

function sendText(response, status, text, type = "text/plain; charset=utf-8") {
  response.writeHead(status, { "content-type": type });
  response.end(text);
}

export function startDaemon({ port, host } = {}) {
  ensureHome();
  let config = loadConfig();
  const store = new Store();
  const tts = new Tts({ getConfig: () => config, logger: log });
  const queue = new SpeechQueue({ speak: (text) => tts.speak(text), logger: log });
  void tts.warmup();
  const announcer = new Announcer({ getConfig: () => config, store, queue, logger: log });

  const clients = new Set();
  const startedAt = Date.now();

  function broadcast(event) {
    const payload = `data: ${JSON.stringify(event)}\n\n`;
    for (const client of clients) {
      try {
        client.write(payload);
      } catch {
        clients.delete(client);
      }
    }
  }

  function updateConfig(patch) {
    config = mergeConfig(config, sanitizeConfigPatch(patch));
    saveConfig(config);
    broadcast({ type: "config", config });
    return config;
  }

  announcer.on("queued", ({ text, events }) => {
    const records = events.map((event) =>
      store.append({
        agent: event.agent,
        distro: event.distro,
        event: event.event,
        kind: event.kind,
        state: event.state,
        sessionId: event.sessionId,
        turnId: event.turnId,
        project: event.project,
        durationMs: event.durationMs,
        message: String(event.message || "").slice(0, 1000),
        text,
        speech: "queued",
      }),
    );
    broadcast({ type: "queued", text, events: records });
  });

  announcer.on("skipped", ({ event, reason }) => {
    if (!event || reason === "duplicate" || reason === "session-start") return;
    store.append({
      agent: event.agent,
      distro: event.distro,
      event: event.event,
      kind: event.kind,
      state: event.state,
      sessionId: event.sessionId,
      turnId: event.turnId,
      project: event.project,
      durationMs: event.durationMs,
      message: String(event.message || "").slice(0, 1000),
      speech: "skipped",
      reason,
    });
    broadcast({ type: "skipped", reason, event });
  });

  queue.on("start", (item) => broadcast({ type: "speech", phase: "start", text: item.text, size: item.size }));
  queue.on("end", (item) => broadcast({ type: "speech", phase: "end", text: item.text, result: item.result }));
  queue.on("failed", (item) => broadcast({ type: "speech", phase: "failed", text: item.text, error: item.error }));

  let adapterCache = { at: 0, value: [] };
  async function adapterStatus() {
    if (Date.now() - adapterCache.at < 3000) return adapterCache.value;
    try {
      const { inspectAdapters } = await import("../adapters/index.mjs");
      const value = await inspectAdapters();
      adapterCache = { at: Date.now(), value };
      return value;
    } catch (error) {
      return [{ error: error.message }];
    }
  }

  const server = http.createServer(async (request, response) => {
    const url = new URL(request.url || "/", `http://${request.headers.host || "127.0.0.1"}`);
    const method = request.method || "GET";

    try {
      if (method === "GET" && url.pathname === "/health") {
        return sendJson(response, 200, { ok: true, pid: process.pid, uptime: Date.now() - startedAt });
      }

      if (method === "GET" && url.pathname === "/api/status") {
        return sendJson(response, 200, {
          ok: true,
          pid: process.pid,
          uptime: Date.now() - startedAt,
          port: server.address()?.port,
          config,
          labels: AGENT_LABELS,
          queue: { size: queue.size },
          tts: tts.status(),
          agents: await adapterStatus(),
          recent: store.recent(1)[0] || null,
        });
      }

      if (method === "GET" && url.pathname === "/api/config") {
        return sendJson(response, 200, config);
      }

      if ((method === "PATCH" || method === "POST") && url.pathname === "/api/config") {
        const patch = JSON.parse((await readBody(request)) || "{}");
        return sendJson(response, 200, updateConfig(patch));
      }

      if (method === "GET" && url.pathname === "/api/events") {
        const limit = Number(url.searchParams.get("limit")) || 100;
        return sendJson(response, 200, store.recent(limit));
      }

      if (method === "GET" && url.pathname === "/api/stream") {
        response.writeHead(200, {
          "content-type": "text/event-stream; charset=utf-8",
          "cache-control": "no-cache",
          connection: "keep-alive",
        });
        response.write(`retry: 3000\n\n`);
        response.write(`data: ${JSON.stringify({ type: "hello", config })}\n\n`);
        clients.add(response);
        const keepAlive = setInterval(() => {
          try {
            response.write(": keep-alive\n\n");
          } catch {
            clearInterval(keepAlive);
            clients.delete(response);
          }
        }, 20000);
        request.on("close", () => {
          clearInterval(keepAlive);
          clients.delete(response);
        });
        return;
      }

      if (method === "POST" && url.pathname === "/api/event") {
        const bodyText = await readBody(request);
        let parsed = {};
        try {
          parsed = bodyText ? JSON.parse(bodyText) : {};
        } catch {
          parsed = { message: bodyText };
        }
        const agent = String(
          url.searchParams.get("agent") || parsed.agent || parsed.agent_id || "unknown",
        ).toLowerCase();
        const distro = String(url.searchParams.get("distro") || parsed.distro || "");
        const payload = parsed.payload && typeof parsed.payload === "object" ? parsed.payload : parsed;
        const event = normalizeHookEvent(agent, payload, {
          event: url.searchParams.get("event") || parsed.event,
          cwd: url.searchParams.get("cwd") || parsed.cwd,
          distro,
          aliases: config.projectAliases,
        });
        if (event.skip) {
          return sendJson(response, 202, { ok: true, skipped: event.reason });
        }
        const result = announcer.submit(event);
        broadcast({ type: "event", event, result });
        return sendJson(response, 202, { ok: true, ...result });
      }

      if (method === "POST" && url.pathname === "/api/notify") {
        const body = JSON.parse((await readBody(request)) || "{}");
        const text = String(body.text || "").trim();
        if (!text) return sendJson(response, 400, { ok: false, error: "text is required" });
        if (!config.enabled) return sendJson(response, 409, { ok: false, error: "notifications are disabled" });
        if (config.pausedUntil > Date.now()) return sendJson(response, 409, { ok: false, error: "paused" });
        queue.push(text, { manual: true });
        const record = store.append({
          agent: String(body.agent || "manual"),
          project: String(body.project || ""),
          kind: "manual",
          state: "completed",
          message: text,
          text,
          speech: "queued",
        });
        broadcast({ type: "queued", text, events: [record], manual: true });
        return sendJson(response, 202, { ok: true });
      }

      if (method === "POST" && url.pathname === "/api/test") {
        const body = JSON.parse((await readBody(request)) || "{}");
        const text = String(body.text || "语音通知测试，音量、语速和详略程度都可以在控制台里调整。").trim();
        queue.push(text, { test: true });
        return sendJson(response, 202, { ok: true, text });
      }

      if (method === "POST" && url.pathname === "/api/shutdown") {
        try {
          fs.unlinkSync(PID_FILE);
        } catch {
          // Already gone.
        }
        log.info("shutdown requested by launcher");
        sendJson(response, 200, { ok: true });
        setTimeout(() => process.exit(0), 100);
        return;
      }

      if (method === "POST" && url.pathname === "/api/pause") {
        const body = JSON.parse((await readBody(request)) || "{}");
        const minutes = Math.max(0, Number(body.minutes) || 0);
        const updated = updateConfig({ pausedUntil: minutes ? Date.now() + minutes * 60000 : 0 });
        return sendJson(response, 200, { ok: true, pausedUntil: updated.pausedUntil });
      }

      if (method === "POST" && url.pathname === "/mcp") {
        try {
          const { handleMcpRequest } = await import("./mcp.mjs");
          return await handleMcpRequest(request, response, {
            getConfig: () => config,
            updateConfig,
            queue,
            store,
            tts,
            status: () => ({ queue: { size: queue.size }, tts: tts.status() }),
          });
        } catch (error) {
          return sendJson(response, 500, { ok: false, error: error.message });
        }
      }

      if (method === "GET") {
        const relative = url.pathname === "/" ? "index.html" : url.pathname.replace(/^\/+/u, "");
        const file = path.resolve(WEB_DIR, relative);
        if (file.startsWith(WEB_DIR) && fs.existsSync(file) && fs.statSync(file).isFile()) {
          const type = MIME[path.extname(file).toLowerCase()] || "application/octet-stream";
          response.writeHead(200, { "content-type": type, "cache-control": "no-cache" });
          fs.createReadStream(file).pipe(response);
          return;
        }
        if (url.pathname === "/favicon.ico") {
          response.writeHead(204);
          response.end();
          return;
        }
      }

      return sendJson(response, 404, { ok: false, error: "not found" });
    } catch (error) {
      log.error(`${method} ${url.pathname}: ${error.message}`);
      return sendJson(response, 500, { ok: false, error: error.message });
    }
  });

  const listenPort = Number(port || process.env.AVN_PORT || config.port || 38472);
  const listenHost = host || config.host || "127.0.0.1";

  return new Promise((resolve, reject) => {
    server.on("error", reject);
    server.listen(listenPort, listenHost, () => {
      fs.writeFileSync(PID_FILE, `${process.pid}\n`);
      log.info(`listening on http://${listenHost}:${listenPort} (pid ${process.pid})`);
      process.stdout.write(`agent-voice-notify listening on http://${listenHost}:${listenPort}\n`);

      const shutdown = () => {
        log.info("shutting down");
        try {
          fs.unlinkSync(PID_FILE);
        } catch {
          // Already gone.
        }
        server.close(() => process.exit(0));
        setTimeout(() => process.exit(0), 1500).unref();
      };
      process.on("SIGINT", shutdown);
      process.on("SIGTERM", shutdown);

      resolve({ server, port: listenPort, host: listenHost, config, store, queue, tts, announcer });
    });
  });
}
