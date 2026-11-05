const $ = (id) => document.getElementById(id);

const state = {
  config: null,
  status: null,
  labels: {},
  events: [],
  seen: new Set(),
};

let saveTimer = null;
let toastTimer = null;
let pausedUntil = 0;

async function api(path, options = {}) {
  const response = await fetch(path, {
    headers: { "content-type": "application/json" },
    ...options,
  });
  if (!response.ok) {
    const text = await response.text();
    throw new Error(text || `HTTP ${response.status}`);
  }
  return response.json();
}

function toast(message) {
  const element = $("toast");
  element.textContent = message;
  element.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    element.hidden = true;
  }, 2200);
}

function nested(path, value) {
  const root = {};
  let cursor = root;
  for (let index = 0; index < path.length - 1; index += 1) {
    cursor[path[index]] = {};
    cursor = cursor[path[index]];
  }
  cursor[path[path.length - 1]] = value;
  return root;
}

function save(patch, { debounce = 0, quiet = false } = {}) {
  clearTimeout(saveTimer);
  const run = async () => {
    try {
      state.config = await api("/api/config", {
        method: "PATCH",
        body: JSON.stringify(patch),
      });
      renderPause();
      if (!quiet) toast("已保存");
    } catch (error) {
      toast(`保存失败：${error.message}`);
    }
  };
  if (debounce) saveTimer = setTimeout(run, debounce);
  else run();
}

function bind(id, path, { type = "change", number = false, debounce = 0 } = {}) {
  const element = $(id);
  element.addEventListener(type, () => {
    const raw = element.type === "checkbox" ? element.checked : element.value;
    const value = number ? Number(raw) : raw;
    if (id === "volume") $("volume-out").textContent = value;
    if (id === "rate") $("rate-out").textContent = value;
    save(nested(path, value), { debounce, quiet: Boolean(debounce) });
  });
}

function renderPause() {
  const paused = pausedUntil > Date.now();
  const button = $("pause-btn");
  button.textContent = paused ? "恢复播报" : "暂停 30 分钟";
  button.classList.toggle("primary", paused);
}

function renderConfig() {
  const config = state.config;
  if (!config) return;

  $("enabled").checked = Boolean(config.enabled);
  $("engine").value = config.engine || "auto";
  $("voice").value = config.voice || "";
  $("volume").value = config.volume;
  $("volume-out").textContent = config.volume;
  $("rate").value = config.rate;
  $("rate-out").textContent = config.rate;
  $("verbosity").value = config.verbosity;
  $("trigger").value = config.trigger;
  $("minDurationSec").value = config.minDurationSec;
  $("coalesceMs").value = config.coalesceMs;
  $("notify-completed").checked = config.notify?.completed !== false;
  $("notify-blocked").checked = config.notify?.blocked !== false;
  $("notify-error").checked = config.notify?.error !== false;
  $("announceSubagents").checked = Boolean(config.announceSubagents);
  $("quiet-enabled").checked = Boolean(config.quietHours?.enabled);
  $("quiet-start").value = config.quietHours?.start || "23:00";
  $("quiet-end").value = config.quietHours?.end || "08:00";
  pausedUntil = Number(config.pausedUntil) || 0;
  renderPause();
}

function renderAgents() {
  const grid = $("agent-grid");
  grid.textContent = "";
  for (const [key, label] of Object.entries(state.labels)) {
    const enabled = state.config?.agents?.[key] !== false;
    const wrapper = document.createElement("label");
    wrapper.classList.toggle("on", enabled);
    const checkbox = document.createElement("input");
    checkbox.type = "checkbox";
    checkbox.checked = enabled;
    const name = document.createElement("span");
    name.textContent = label;
    wrapper.append(checkbox, name);
    checkbox.addEventListener("change", () => {
      wrapper.classList.toggle("on", checkbox.checked);
      save(nested(["agents", key], checkbox.checked));
    });
    grid.append(wrapper);
  }
}

function agentName(agent, distro) {
  const label = state.labels[agent] || agent || "手动";
  return distro ? `${label} WSL` : label;
}

function stateLabel(value) {
  if (value === "blocked") return "等待确认";
  if (value === "error") return "出错";
  if (value === "manual") return "手动";
  return "完成";
}

function renderAdapters() {
  const body = $("adapter-table").querySelector("tbody");
  body.textContent = "";
  const agents = state.status?.agents || [];
  for (const item of agents) {
    if (item.error) {
      const row = document.createElement("tr");
      const scope = document.createElement("td");
      scope.textContent = item.label || item.agent || item.scope || "—";
      const status = document.createElement("td");
      status.innerHTML = '<span class="pill err">错误</span>';
      const file = document.createElement("td");
      file.className = "mono";
      file.textContent = item.file || "";
      const note = document.createElement("td");
      note.className = "muted";
      note.textContent = item.error;
      row.append(scope, status, file, note);
      body.append(row);
      continue;
    }

    const row = document.createElement("tr");
    const scope = document.createElement("td");
    scope.textContent = item.label || item.agent || item.scope || "—";

    const status = document.createElement("td");
    const pill = document.createElement("span");
    pill.className = `pill ${item.installed ? "ok" : "err"}`;
    pill.textContent = item.installed ? "已安装" : "未安装";
    status.append(pill);

    const file = document.createElement("td");
    file.className = "mono";
    file.textContent = item.file || "";

    const note = document.createElement("td");
    note.className = item.note?.includes("批准") ? "hint warn" : "muted";
    note.textContent = item.note || "";

    row.append(scope, status, file, note);
    body.append(row);
  }
}

function renderHistory() {
  const body = $("history-table").querySelector("tbody");
  body.textContent = "";
  for (const event of state.events.slice(0, 60)) {
    const row = document.createElement("tr");
    const time = document.createElement("td");
    time.className = "muted";
    time.textContent = new Date(event.ts).toLocaleTimeString("zh-CN", { hour12: false });
    const agent = document.createElement("td");
    agent.textContent = agentName(event.agent, event.distro);
    const project = document.createElement("td");
    project.textContent = event.project || "—";
    const status = document.createElement("td");
    const pill = document.createElement("span");
    pill.className = `pill ${event.speech === "skipped" ? "warn" : event.state === "error" ? "err" : "ok"}`;
    pill.textContent = event.speech === "skipped" ? "未播报" : stateLabel(event.state);
    status.append(pill);
    const spoken = document.createElement("td");
    spoken.className = "spoken";
    spoken.textContent = event.text || (event.reason ? `原因：${event.reason}` : "");
    row.append(time, agent, project, status, spoken);
    body.append(row);
  }
  $("history-hint").textContent = `${state.events.length} 条`;
}

function renderStatus() {
  const status = state.status;
  const dot = $("dot");
  const ok = status?.ok !== false;
  dot.classList.toggle("ok", ok);
  dot.classList.toggle("off", !ok);
  const tts = status?.tts || {};
  const engine = tts.engine || "idle";
  const engineText = engine === "edge" ? "Edge" : engine === "sapi" ? "SAPI" : engine === "dry" ? "Dry run" : "待机";
  $("engine-state").textContent = tts.error ? `${engineText} · 上次回退：${tts.error}` : engineText;
  $("engine-state").className = tts.error ? "hint warn" : "hint";
  $("queue-badge").textContent = `队列 ${status?.queue?.size ?? 0}`;
  $("subtitle").textContent = ok
    ? `daemon pid ${status.pid} · 端口 ${status.port} · ${engineText}`
    : "daemon 未连接";
}

async function refreshStatus() {
  try {
    state.status = await api("/api/status");
    state.labels = state.status.labels || state.labels;
    renderStatus();
    renderAdapters();
  } catch (error) {
    state.status = { ok: false };
    renderStatus();
  }
}

async function load() {
  const [config, status, events] = await Promise.all([
    api("/api/config"),
    api("/api/status"),
    api("/api/events?limit=80"),
  ]);
  state.config = config;
  state.status = status;
  state.labels = status.labels || {};
  state.events = events;
  state.seen = new Set(events.map((event) => event.id));
  renderConfig();
  renderAgents();
  renderStatus();
  renderAdapters();
  renderHistory();
}

function pushEvent(event) {
  if (!event || !event.id || state.seen.has(event.id)) return;
  state.seen.add(event.id);
  state.events.unshift(event);
  state.events = state.events.slice(0, 120);
  renderHistory();
}

function connectStream() {
  const stream = new EventSource("/api/stream");
  stream.onmessage = (message) => {
    let payload;
    try {
      payload = JSON.parse(message.data);
    } catch {
      return;
    }

    if (payload.type === "hello") {
      state.config = payload.config;
      renderConfig();
      return;
    }
    if (payload.type === "config") {
      state.config = payload.config;
      pausedUntil = Number(payload.config.pausedUntil) || 0;
      renderPause();
      const active = document.activeElement;
      if (!active || !["INPUT", "SELECT"].includes(active.tagName)) renderConfig();
      return;
    }
    if (payload.type === "queued") {
      for (const event of payload.events || []) pushEvent(event);
      return;
    }
    if (payload.type === "skipped") {
      void refreshStatus();
      return;
    }
    if (payload.type === "speech") {
      if (payload.phase === "start") $("queue-badge").textContent = `正在播报`;
      if (payload.phase === "end") {
        $("queue-badge").textContent = "队列 0";
        void refreshStatus();
      }
      if (payload.phase === "failed") toast(`播报失败：${payload.error}`);
    }
  };
  stream.onerror = () => {
    // EventSource reconnects on its own.
  };
}

function bindControls() {
  bind("enabled", ["enabled"]);
  bind("engine", ["engine"]);
  bind("voice", ["voice"]);
  bind("volume", ["volume"], { type: "input", number: true, debounce: 250 });
  bind("rate", ["rate"], { type: "input", number: true, debounce: 250 });
  bind("verbosity", ["verbosity"]);
  bind("trigger", ["trigger"]);
  bind("minDurationSec", ["minDurationSec"], { number: true });
  bind("coalesceMs", ["coalesceMs"], { number: true });
  bind("notify-completed", ["notify", "completed"]);
  bind("notify-blocked", ["notify", "blocked"]);
  bind("notify-error", ["notify", "error"]);
  bind("announceSubagents", ["announceSubagents"]);
  bind("quiet-enabled", ["quietHours", "enabled"]);
  bind("quiet-start", ["quietHours", "start"]);
  bind("quiet-end", ["quietHours", "end"]);

  $("pause-btn").addEventListener("click", async () => {
    const paused = pausedUntil > Date.now();
    try {
      const result = await api("/api/pause", {
        method: "POST",
        body: JSON.stringify({ minutes: paused ? 0 : 30 }),
      });
      pausedUntil = Number(result.pausedUntil) || 0;
      renderPause();
      toast(paused ? "已恢复播报" : "已暂停 30 分钟");
    } catch (error) {
      toast(`操作失败：${error.message}`);
    }
  });

  $("test-btn").addEventListener("click", async () => {
    try {
      await api("/api/test", {
        method: "POST",
        body: JSON.stringify({ text: $("test-text").value }),
      });
      toast("已发送试听");
    } catch (error) {
      toast(`试听失败：${error.message}`);
    }
  });
}

async function main() {
  bindControls();
  try {
    await load();
    connectStream();
    setInterval(refreshStatus, 5000);
  } catch (error) {
    $("subtitle").textContent = `无法连接 daemon：${error.message}`;
    $("dot").classList.add("off");
  }
}

void main();
