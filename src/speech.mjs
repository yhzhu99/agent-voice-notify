import { EventEmitter } from "node:events";

export class SpeechQueue extends EventEmitter {
  constructor({ speak, logger }) {
    super();
    this.speak = speak;
    this.logger = logger;
    this.items = [];
    this.running = false;
  }

  get size() {
    return this.items.length + (this.running ? 1 : 0);
  }

  push(text, meta = {}) {
    const clean = String(text || "").trim();
    if (!clean) return;
    this.items.push({ text: clean, meta, queuedAt: Date.now() });
    this.emit("queued", { text: clean, size: this.size });
    void this.run();
  }

  async run() {
    if (this.running) return;
    this.running = true;
    while (this.items.length) {
      const item = this.items.shift();
      this.emit("start", { ...item, size: this.size });
      try {
        const result = await this.speak(item.text);
        this.emit("end", { ...item, result, size: this.size });
      } catch (error) {
        this.logger.error(`speech failed: ${error.message}`);
        this.emit("failed", { ...item, error: error.message });
      }
    }
    this.running = false;
    this.emit("idle");
  }

  clear() {
    this.items.length = 0;
  }
}
