import { EventEmitter } from "node:events";
import { decide } from "./policy.mjs";
import { buildCombined } from "./summary.mjs";
import { dedupeKey } from "./normalize.mjs";
import { summarizeWithDeepSeek } from "./summarize.mjs";

export class Announcer extends EventEmitter {
  constructor({ getConfig, store, queue, logger }) {
    super();
    this.getConfig = getConfig;
    this.store = store;
    this.queue = queue;
    this.logger = logger;
    this.pending = [];
    this.timer = null;
  }

  get pendingCount() {
    return this.pending.length;
  }

  submit(event) {
    const config = this.getConfig();

    if (event.kind === "session_start") {
      this.store.startSession(event.agent, event.sessionId, event.project);
      this.emit("session", event);
      return { ok: false, reason: "session-start" };
    }

    this.store.touchSession(event.agent, event.sessionId);
    if (!event.durationMs) {
      event.durationMs = this.store.durationFor(event.agent, event.sessionId);
    }

    const key = dedupeKey(event);
    if (this.store.isDuplicate(key)) {
      this.emit("skipped", { event, reason: "duplicate" });
      return { ok: false, reason: "duplicate" };
    }

    const decision = decide(event, config, this.store);
    if (!decision.ok) {
      this.emit("skipped", { event, reason: decision.reason });
      return decision;
    }

    this.pending.push(event);
    this.schedule(config);
    return { ok: true, queued: true, pending: this.pending.length };
  }

  schedule(config) {
    clearTimeout(this.timer);
    this.timer = setTimeout(() => {
      void this.flush();
    }, Math.max(300, Number(config.coalesceMs) || 2500));
  }

  async summarize(events, config) {
    if (events.length > 3) return [];
    if ((config.verbosity || "standard") === "minimal") return [];
    return Promise.all(
      events.map(async (event) => {
        try {
          return await summarizeWithDeepSeek(event, config, this.logger);
        } catch (error) {
          this.logger.warn(`deepseek summary failed: ${error.message}`);
          return "";
        }
      }),
    );
  }

  async flush() {
    clearTimeout(this.timer);
    this.timer = null;
    const events = this.pending.splice(0);
    if (!events.length) return;

    try {
      const config = this.getConfig();
      const active = events.filter((event) => decide(event, config, this.store, Date.now()).ok);
      if (!active.length) return;

      const summaries = await this.summarize(active, config);
      const text = buildCombined(active, config, summaries);
      this.queue.push(text, { events: active });
      this.emit("queued", { text, events: active });
    } catch (error) {
      this.logger.error(`announce failed: ${error.message}`);
    }
  }

  clear() {
    clearTimeout(this.timer);
    this.timer = null;
    const dropped = this.pending.splice(0);
    if (dropped.length) this.emit("skipped", { dropped, reason: "cleared" });
  }
}
