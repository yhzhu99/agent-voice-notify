import fs from "node:fs";
import { EVENTS_FILE, ensureHome } from "./paths.mjs";

const MAX_EVENTS = 500;
const MAX_SEEN = 4000;

export class Store {
  constructor({ eventsFile = EVENTS_FILE } = {}) {
    this.eventsFile = eventsFile;
    this.events = [];
    this.seen = new Map();
    this.sessions = new Map();
    this.counter = 0;
    ensureHome();
    this.load();
  }

  load() {
    try {
      const text = fs.readFileSync(this.eventsFile, "utf8");
      const lines = text.split(/\r?\n/u).filter(Boolean);
      for (const line of lines.slice(-MAX_EVENTS)) {
        try {
          this.events.push(JSON.parse(line));
        } catch {
          // Skip a corrupt line rather than losing the rest of the history.
        }
      }
    } catch {
      // First run.
    }
  }

  append(event) {
    this.counter += 1;
    const stored = {
      ...event,
      id: `${Date.now().toString(36)}-${this.counter.toString(36)}`,
      ts: event.ts || Date.now(),
    };
    this.events.push(stored);
    if (this.events.length > MAX_EVENTS) {
      this.events.splice(0, this.events.length - MAX_EVENTS);
    }
    try {
      fs.appendFileSync(this.eventsFile, `${JSON.stringify(stored)}\n`);
      this.rotateIfNeeded();
    } catch {
      // History is best effort; the notification itself must still run.
    }
    return stored;
  }

  rotateIfNeeded() {
    try {
      const stat = fs.statSync(this.eventsFile);
      if (stat.size < 4 * 1024 * 1024) return;
      fs.renameSync(this.eventsFile, `${this.eventsFile}.1`);
    } catch {
      // Ignore.
    }
  }

  recent(limit = 100) {
    const count = Math.max(1, Math.min(MAX_EVENTS, Number(limit) || 100));
    return this.events.slice(-count).reverse();
  }

  isDuplicate(key, ttlMs = 10 * 60 * 1000) {
    const now = Date.now();
    for (const [existing, timestamp] of this.seen) {
      if (now - timestamp > ttlMs) this.seen.delete(existing);
    }
    if (this.seen.has(key)) return true;
    this.seen.set(key, now);
    if (this.seen.size > MAX_SEEN) {
      const oldest = this.seen.keys().next().value;
      this.seen.delete(oldest);
    }
    return false;
  }

  startSession(agent, sessionId, project) {
    if (!sessionId) return;
    const key = `${agent}|${sessionId}`;
    if (this.sessions.has(key)) return;
    this.sessions.set(key, { agent, project, startedAt: Date.now(), lastAt: Date.now() });
  }

  touchSession(agent, sessionId) {
    if (!sessionId) return;
    const key = `${agent}|${sessionId}`;
    const session = this.sessions.get(key);
    if (session) session.lastAt = Date.now();
  }

  durationFor(agent, sessionId) {
    if (!sessionId) return 0;
    const session = this.sessions.get(`${agent}|${sessionId}`);
    if (!session) return 0;
    return Math.max(0, Date.now() - session.startedAt);
  }

  clearSessions() {
    this.sessions.clear();
  }
}
