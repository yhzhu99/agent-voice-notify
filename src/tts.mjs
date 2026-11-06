import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { HOME, SAPI_SCRIPT } from "./paths.mjs";
import { clamp } from "./util.mjs";
import { MsEdgeTTS, OUTPUT_FORMAT } from "msedge-tts";

function run(command, args, { input, timeoutMs = 30000 } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, {
      stdio: ["pipe", "ignore", "pipe"],
      windowsHide: true,
    });
    let stderr = "";
    const timer = setTimeout(() => {
      child.kill("SIGKILL");
      reject(new Error(`${path.basename(command)} timed out`));
    }, timeoutMs);
    child.stderr.on("data", (chunk) => {
      stderr += chunk.toString("utf8");
    });
    child.on("error", (error) => {
      clearTimeout(timer);
      reject(error);
    });
    child.on("close", (code) => {
      clearTimeout(timer);
      if (code === 0) resolve();
      else reject(new Error(`${path.basename(command)} exited with ${code}: ${stderr.trim()}`));
    });
    if (input !== undefined) child.stdin.end(input, "utf8");
    else child.stdin.end();
  });
}

export class Tts {
  constructor({ getConfig, logger }) {
    this.getConfig = getConfig;
    this.logger = logger;
    this.edge = null;
    this.edgeVoice = "";
    this.last = { engine: "", error: "", at: 0 };
  }

  async warmup() {
    const config = this.getConfig();
    if (config.engine === "sapi") return;
    const voice = config.voice || "zh-CN-XiaoxiaoNeural";
    try {
      const edge = new MsEdgeTTS({ connectionTimeoutMs: 8000, synthesisTimeoutMs: 20000 });
      await edge.setMetadata(voice, OUTPUT_FORMAT.AUDIO_24KHZ_48KBITRATE_MONO_MP3);
      this.edge?.close?.();
      this.edge = edge;
      this.edgeVoice = voice;
      this.logger.info(`edge tts warmed up with ${voice}`);
    } catch (error) {
      this.logger.warn(`edge tts warmup failed: ${error.message}`);
    }
  }

  async edgeSpeak(text, config) {
    const voice = config.voice || "zh-CN-XiaoxiaoNeural";
    if (!this.edge || this.edgeVoice !== voice) {
      this.edge?.close?.();
      this.edge = new MsEdgeTTS({ connectionTimeoutMs: 8000, synthesisTimeoutMs: 20000 });
      await this.edge.setMetadata(voice, OUTPUT_FORMAT.AUDIO_24KHZ_48KBITRATE_MONO_MP3);
      this.edgeVoice = voice;
    }

    fs.mkdirSync(path.join(HOME, "tmp"), { recursive: true });
    const directory = fs.mkdtempSync(path.join(HOME, "tmp", `speech-${process.pid}-`));
    try {
      const rate = clamp(Number(config.rate) || 0, -5, 5) * 10;
      const { audioFilePath } = await this.edge.toFile(directory, text, {
        rate: `${rate >= 0 ? "+" : ""}${rate}%`,
      });
      await this.playFile(audioFilePath, config.volume);
      return { engine: "edge" };
    } finally {
      try {
        fs.rmSync(directory, { recursive: true, force: true });
      } catch {
        // Temp cleanup is best effort.
      }
    }
  }

  async playFile(file, volume) {
    const level = Math.round(clamp(Number(volume) || 0, 0, 100));
    const ffplay = process.env.AVN_FFPLAY || "ffplay";
    await run(
      ffplay,
      ["-nodisp", "-autoexit", "-loglevel", "error", "-volume", String(level), file],
      { timeoutMs: 120000 },
    );
  }

  async macSpeak(text, config) {
    if (process.platform !== "darwin") {
      throw new Error("say fallback is only available on macOS");
    }
    const voice = config.macVoice || "Ting-Ting";
    const rate = Math.round(175 + (Number(config.rate) || 0) * 10);
    await run("say", ["-v", voice, "-r", String(rate), text], { timeoutMs: 60000 });
    return { engine: "say" };
  }

  async platformSpeak(text, config) {
    if (process.platform === "win32") return this.sapiSpeak(text, config);
    if (process.platform === "darwin") return this.macSpeak(text, config);
    throw new Error("no local TTS fallback on this platform");
  }

  async sapiSpeak(text, config) {
    if (process.platform !== "win32") {
      throw new Error("SAPI fallback is only available on Windows");
    }
    const rate = Math.round(clamp(Number(config.rate) || 0, -10, 10));
    const volume = Math.round(clamp(Number(config.volume) || 0, 0, 100));
    const voice = config.sapiVoice || "Microsoft Huihui Desktop";
    await run(
      "powershell.exe",
      [
        "-NoProfile",
        "-ExecutionPolicy",
        "Bypass",
        "-File",
        SAPI_SCRIPT,
        "-Volume",
        String(volume),
        "-Rate",
        String(rate),
        "-Voice",
        voice,
      ],
      { input: text, timeoutMs: 60000 },
    );
    return { engine: "sapi" };
  }

  async speak(text, override = {}) {
    const config = { ...this.getConfig(), ...override };
    const engine = config.engine || "auto";
    if (process.env.AVN_DRY_RUN === "1") {
      this.last = { engine: "dry", error: "", at: Date.now(), text };
      this.logger.info(`dry-run speech: ${text}`);
      return { engine: "dry" };
    }

    if (engine === "sapi") {
      const result = await this.platformSpeak(text, config);
      this.last = { ...result, error: "", at: Date.now(), text };
      return result;
    }

    try {
      const result = await this.edgeSpeak(text, config);
      this.last = { ...result, error: "", at: Date.now(), text };
      return result;
    } catch (error) {
      this.edge?.close?.();
      this.edge = null;
      this.edgeVoice = "";
      if (engine === "edge") throw error;
      this.logger.warn(`edge tts failed, falling back to the local voice: ${error.message}`);
      const result = await this.platformSpeak(text, config);
      this.last = { ...result, error: error.message, at: Date.now(), text };
      return result;
    }
  }

  status() {
    return {
      engine: this.last.engine,
      error: this.last.error,
      at: this.last.at,
      platform: process.platform,
    };
  }
}
