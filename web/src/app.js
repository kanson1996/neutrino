import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { messageSignature } from "./message-signature.js";
import { nextReconnectDelay } from "./reconnect.js";
import "@xterm/xterm/css/xterm.css";
import "./styles.css";

marked.setOptions({ gfm: true, breaks: true });
DOMPurify.addHook("afterSanitizeAttributes", (node) => {
  if (node.tagName === "A") {
    node.setAttribute("target", "_blank");
    node.setAttribute("rel", "noopener noreferrer");
  }
});

const root = document.getElementById("app");
const STATUS = {
  running: "运行中", waiting: "等你确认", idle: "空闲",
  ended: "已结束", failed: "异常", offline: "离线", unknown: "未知",
};
const S = {
  me: null, config: null, summary: null, unread: 0,
  cleanup: null, poll: null, pollBusy: false, session: null,
  terminal: null, reportRaw: "", reports: [], pushEnabled: false,
};

const esc = (v) => String(v ?? "").replace(/[&<>"']/g, (c) => ({
  "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
}[c]));
const md = (text) => DOMPurify.sanitize(marked.parse(text || ""));
const statusText = (s) => STATUS[s] || STATUS.unknown;
const statusClass = (s) => (STATUS[s] ? s : "unknown");
const fmtTime = (ms) => {
  if (!ms) return "";
  const d = new Date(ms), now = new Date();
  const sameDay = d.toDateString() === now.toDateString();
  return sameDay
    ? d.toLocaleTimeString("zh-CN", { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" });
};
const ago = (ms) => {
  if (!ms) return "";
  const diff = Date.now() - ms;
  if (diff < 60000) return "刚刚";
  if (diff < 3600000) return Math.floor(diff / 60000) + " 分钟前";
  if (diff < 86400000) return Math.floor(diff / 3600000) + " 小时前";
  return fmtTime(ms);
};
const bytes = (n) => {
  if (!n) return "";
  const g = n / 1024 / 1024 / 1024;
  if (g >= 1) return g.toFixed(1) + "G";
  return Math.round(n / 1024 / 1024) + "M";
};
const b64encode = (bytes) => {
  let s = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    s += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
  }
  return btoa(s);
};
const b64decode = (str) => {
  const bin = atob(str || "");
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
};

async function api(path, opts = {}) {
  const init = { credentials: "same-origin", headers: { Accept: "application/json" }, ...opts };
  if (init.body && typeof init.body !== "string") {
    init.headers = { ...init.headers, "Content-Type": "application/json" };
    init.body = JSON.stringify(init.body);
  }
  const res = await fetch(path, init);
  if (res.status === 401) {
    showLogin("登录已过期，请重新登录");
    throw new Error("登录已过期");
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText || "请求失败");
  return data;
}

function toast(message) {
  document.querySelectorAll(".toast").forEach((n) => n.remove());
  const el = document.createElement("div");
  el.className = "toast fade";
  el.textContent = message;
  document.body.appendChild(el);
  setTimeout(() => el.remove(), 2600);
}

const icons = {
  home: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M4 10.5 12 4l8 6.5V20a1 1 0 0 1-1 1h-5v-6h-4v6H5a1 1 0 0 1-1-1z"/></svg>`,
  sessions: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M4 5h16M4 12h16M4 19h10"/></svg>`,
  reports: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M6 3h9l4 4v14H6z"/><path d="M14 3v5h5M9 12h7M9 16h7"/></svg>`,
  settings: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><circle cx="12" cy="12" r="3"/><path d="M19 12a7 7 0 0 0-.1-1.2l2-1.5-2-3.4-2.3 1a7 7 0 0 0-2-1.2L14.2 3h-4l-.4 2.5a7 7 0 0 0-2 1.2l-2.3-1-2 3.4 2 1.5A7 7 0 0 0 5 12c0 .4 0 .8.1 1.2l-2 1.5 2 3.4 2.3-1a7 7 0 0 0 2 1.2L10.2 21h4l.4-2.5a7 7 0 0 0 2-1.2l2.3 1 2-3.4-2-1.5c.1-.4.1-.8.1-1.2z"/></svg>`,
  bell: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M18 9a6 6 0 1 0-12 0c0 6-2 7-2 7h16s-2-1-2-7M10 20h4"/></svg>`,
  plus: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 5v14M5 12h14"/></svg>`,
  back: `<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2"><path d="m14 6-6 6 6 6"/></svg>`,
  terminal: `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="m5 7 5 5-5 5M13 17h6"/></svg>`,
};

function tabbar(active) {
  const item = (key, label, href) => `
    <a class="tab ${active === key ? "active" : ""}" href="${href}" data-nav="${href}">
      ${icons[key]}<span>${label}</span>
    </a>`;
  return `<nav class="tabbar">
    ${item("home", "机器", "#/")}
    ${item("sessions", "会话", "#/sessions")}
    ${item("reports", "日报", "#/reports")}
    ${item("settings", "我的", "#/settings")}
  </nav>`;
}

function shell(active, content) {
  root.innerHTML = `
    <div class="app">
      <header class="topbar">
        <a class="brand" href="#/" data-nav="#/"><span class="brand-mark"></span>neutrino</a>
        <span class="top-spacer"></span>
        <div class="top-actions">
          <a class="icon-btn ${S.unread ? "has-badge" : ""}" href="#/inbox" data-nav="#/inbox" aria-label="通知">
            ${icons.bell}${S.unread ? `<span class="badge">${S.unread > 99 ? "99+" : S.unread}</span>` : ""}
          </a>
          <a class="icon-btn" href="#/settings" data-nav="#/settings" aria-label="设置">${icons.settings}</a>
        </div>
      </header>
      <main>${content}</main>
      ${tabbar(active)}
    </div>`;
}

function renderErrorPage(err) {
  shell("home", `
    <div class="page-head"><div class="grow"><h1>出了点问题</h1></div></div>
    <div class="error-box">${esc(err.message || err)}</div>
    <div style="margin-top:12px"><button class="btn" data-action="reload">重试</button></div>`);
}

function showLogin(message = "") {
  S.me = null;
  S.cleanup = null;
  root.innerHTML = `
    <div class="login-wrap">
      <div class="login-card fade">
        <div class="login-logo"><span class="brand-mark"></span>neutrino</div>
        <p>Claude Code 的遥控器。请登录你的自托管 hub。</p>
        <form data-form="login">
          <div class="field">
            <label for="password">管理员密码</label>
            <input id="password" name="password" type="password" autocomplete="current-password" autofocus required>
          </div>
          <button class="btn primary" type="submit">登录</button>
          <div class="login-error" id="login-error">${esc(message)}</div>
        </form>
      </div>
    </div>`;
}

async function boot() {
  cleanup();
  try {
    S.me = await api("/api/me");
    S.config = await api("/api/config");
    await loadSummary();
    await loadBadge();
    if ("serviceWorker" in navigator) navigator.serviceWorker.register("/sw.js").catch(() => {});
    await route();
  } catch (e) {
    if (!S.me) showLogin();
  }
}

async function loadSummary() {
  S.summary = await api("/api/summary");
}

async function loadBadge() {
  try {
    const data = await api("/api/inbox");
    S.unread = data.unread || 0;
  } catch (_) {}
}

function cleanup() {
  if (S.poll) clearInterval(S.poll);
  S.poll = null;
  S.pollBusy = false;
  S.session = null;
  if (S.terminal) {
    // Null out first so a late onclose from the old socket cannot schedule a
    // reconnect for a page the user already left.
    const t = S.terminal;
    S.terminal = null;
    t.closed = true;
    if (t.timer) clearTimeout(t.timer);
    if (t.resize) window.removeEventListener("resize", t.resize);
    try { t.ws && t.ws.close(); } catch (_) {}
    try { t.ro && t.ro.disconnect(); } catch (_) {}
    try { t.term && t.term.dispose(); } catch (_) {}
  }
  document.querySelectorAll(".sheet-backdrop").forEach((n) => n.remove());
}

async function route() {
  cleanup();
  if (!S.me) return;
  const path = (location.hash.replace(/^#/, "") || "/");
  const seg = path.split("/").filter(Boolean).map(decodeURIComponent);
  try {
    if (!seg.length) return renderHome();
    if (seg[0] === "sessions") return await renderSessions(seg[1]);
    if (seg[0] === "s" && seg.length >= 3) return await renderSession(seg[1], seg[2]);
    if (seg[0] === "reports") return await renderReports();
    if (seg[0] === "inbox") return await renderInbox();
    if (seg[0] === "settings") return await renderSettings();
    return renderHome();
  } catch (e) {
    if (!S.me) return;
    renderErrorPage(e);
  }
}

function allSessions() {
  const out = [];
  for (const n of S.summary?.nodes || []) {
    for (const s of n.sessions || []) out.push({ ...s, node_id: n.id, node_name: n.name });
  }
  return out;
}

function findSession(nodeId, id) {
  return allSessions().find((s) => s.node_id === nodeId && s.id === id) || null;
}

function nodeDot(node) {
  if (!node.online) return "offline";
  if ((node.counts?.waiting || 0) > 0) return "waiting";
  return "online";
}

function nodeName(id) {
  return (S.summary?.nodes || []).find((n) => n.id === id)?.name || id || "node";
}

function nodeSummaryLine(node) {
  const m = node.metrics || {};
  const parts = [];
  if (m.mem_total && m.mem_used) parts.push("内存 " + bytes(m.mem_used) + "/" + bytes(m.mem_total));
  if (m.gpu) parts.push(m.gpu);
  if (m.load1) parts.push("load " + m.load1);
  if (parts.length === 0) parts.push(node.hostname || "");
  return parts.filter(Boolean).join(" · ");
}

function statusPill(status) {
  return `<span class="status ${statusClass(status)}">${statusText(status)}</span>`;
}

function renderHome() {
  const nodes = S.summary?.nodes || [];
  const recent = (S.summary?.recent || []).slice(0, 3);
  const recentHtml = recent.length ? recent.map((s) => `
    <a class="recent-card" data-nav="#/s/${encodeURIComponent(s.node_id)}/${encodeURIComponent(s.id)}">
      <div class="recent-top">
        <span class="dot ${s.status === "waiting" ? "waiting" : (s.status === "running" ? "online" : (s.status === "offline" ? "offline" : ""))}"></span>
        <span>${esc(s.node_name || nodeName(s.node_id))}</span>
        <span class="top-spacer"></span>
        <span>${ago(s.last_active)}</span>
      </div>
      <div class="recent-title">${esc(s.title || "未命名会话")}</div>
      <div class="recent-meta">${statusPill(s.status)}<span class="session-cwd mono">${esc(s.cwd || "")}</span></div>
    </a>`).join("") : `<div class="empty">还没有会话。接入一台机器，然后开始第一条会话。</div>`;
  const nodesHtml = nodes.length ? nodes.map((n) => `
    <a class="node-card" data-nav="#/sessions/${encodeURIComponent(n.id)}">
      <span class="dot ${nodeDot(n)}"></span>
      <div class="node-main">
        <div class="node-title">${esc(n.name)} ${n.online ? "" : `<span class="chip">离线</span>`}</div>
        <div class="node-meta">${esc(nodeSummaryLine(n))}</div>
        <div class="node-counts">
          ${n.counts?.running ? `<span class="chip accent">${n.counts.running} 运行</span>` : ""}
          ${n.counts?.waiting ? `<span class="chip warn">${n.counts.waiting} 待确认</span>` : ""}
          ${!n.counts?.running && !n.counts?.waiting ? `<span class="chip">${n.sessions?.length || 0} 个会话</span>` : ""}
        </div>
      </div>
      <span class="node-chevron">›</span>
    </a>`).join("") : `<div class="empty">还没有机器。先接入你的第一台。</div>`;
  shell("home", `
    <div class="page-head">
      <div class="grow"><div class="eyebrow">指挥台</div><h1>继续</h1><p>所有机器上的 Claude 会话，都在这里。</p></div>
      <button class="btn primary" data-action="newSession">＋ 新建</button>
    </div>
    <section class="section"><div class="recent-grid">${recentHtml}</div></section>
    <section class="section">
      <div class="section-head"><h2>机器</h2><span class="count">${nodes.length}</span><span class="grow"></span>
        <button class="btn small" data-action="enroll">接入机器</button>
      </div>
      <div class="node-list">${nodesHtml}</div>
    </section>`);
}

async function renderSessions(nodeId) {
  let sessions = [];
  let title = "全部会话";
  let node = null;
  if (nodeId) {
    node = (S.summary?.nodes || []).find((n) => n.id === nodeId);
    title = node?.name || nodeId;
    const data = await api("/api/sessions?node=" + encodeURIComponent(nodeId));
    sessions = (data.sessions || []).map((s) => ({ ...s, node_id: nodeId, node_name: title }));
  } else {
    sessions = allSessions().sort((a, b) => (b.last_active || 0) - (a.last_active || 0));
  }
  const rows = sessions.length ? sessions.map((s) => `
    <a class="session-row" data-nav="#/s/${encodeURIComponent(s.node_id)}/${encodeURIComponent(s.id)}">
      <div class="session-row-main">
        <div class="session-title">${esc(s.title || "未命名会话")}</div>
        <div class="session-meta">
          ${s.node_id ? `<span class="chip">${esc(s.node_name || s.node_id)}</span>` : ""}
          <span class="session-cwd">${esc(s.cwd || "")}</span>
        </div>
      </div>
      <div class="session-side">
        ${statusPill(s.status)}
        <span>${ago(s.last_active)}</span>
        <span class="node-chevron">›</span>
      </div>
    </a>`).join("") : `<div class="empty">${nodeId ? "这台机器还没有会话。" : "还没有会话。"}</div>`;
  shell("sessions", `
    <div class="page-head">
      <div class="grow">
        <a class="backline" href="#/" data-nav="#/">${icons.back} 返回</a>
        <h1>${esc(title)}</h1>
        <p>${nodeId ? "这台机器上的原生 Claude 会话" : "所有机器上的原生 Claude 会话"}</p>
      </div>
      <button class="btn primary" data-action="newSession" data-node="${esc(nodeId || "")}">＋ 新建</button>
    </div>
    <div class="session-list">${rows}</div>`);
}

async function loadSession(nodeId, id) {
  let info = findSession(nodeId, id);
  try {
    const data = await api("/api/sessions?node=" + encodeURIComponent(nodeId));
    const found = (data.sessions || []).find((s) => s.id === id);
    if (found) info = { ...found, node_id: nodeId, node_name: info?.node_name };
  } catch (_) {}
  if (!info) info = { id, node_id: nodeId, title: id.slice(0, 8), cwd: "", status: "unknown", last_active: 0 };
  return info;
}

function renderToolInput(input) {
  if (!input) return "";
  let obj = input;
  if (typeof input === "string") {
    try { obj = JSON.parse(input); } catch (_) { return esc(input); }
  }
  return esc(JSON.stringify(obj, null, 2));
}

function toolSummary(input) {
  if (!input) return "";
  let obj = input;
  if (typeof input === "string") { try { obj = JSON.parse(input); } catch (_) { return input; } }
  if (!obj || typeof obj !== "object") return "";
  for (const k of ["command", "file_path", "path", "pattern", "url", "query"]) {
    if (typeof obj[k] === "string") return obj[k];
  }
  return "";
}

function renderBlocks(blocks) {
  return (blocks || []).map((b) => {
    if (b.type === "text") {
      return `<div class="msg-bubble">${md(b.text)}</div>`;
    }
    if (b.type === "thinking") {
      return `<details class="thinking"><summary>思考过程</summary><pre>${esc(b.text)}</pre></details>`;
    }
    if (b.type === "tool_use") {
      const sum = toolSummary(b.input);
      return `<div class="tool-card">
        <div class="tool-head"><span class="tool-name">${esc(b.name || "tool")}</span><span class="tool-args">${esc(sum)}</span></div>
        <div class="tool-body"><pre>${renderToolInput(b.input)}</pre></div>
      </div>`;
    }
    if (b.type === "tool_result") {
      return `<div class="tool-result ${b.is_error ? "error" : ""}">
        <div class="tool-result-label">${b.is_error ? "工具错误" : "工具输出"}</div>
        <pre>${esc(b.content || "")}</pre>
      </div>`;
    }
    return "";
  }).join("");
}

function renderMessagesHTML(messages, info) {
  if (!messages?.length) {
    if (info && !info.live && !info.attachable && info.resumable === false) {
      return `<div class="empty">没有找到这个会话的对话记录（transcript）。它可能启动时就退出了，无法继续。</div>`;
    }
    return `<div class="empty">还没有消息。会话可能刚刚启动，或还在等待 Claude 的第一次回复。</div>`;
  }
  return messages.map((m) => {
    const isToolOnly = (m.blocks || []).every((b) => b.type === "tool_result");
    const role = m.role === "user" ? (isToolOnly ? "工具输出" : "你") : "Claude";
    return `<div class="msg ${m.role} ${m.is_sidechain ? "sidechain" : ""}">
      <div class="msg-role">${esc(role)}${m.is_sidechain ? "<span>· 子代理</span>" : ""}<span>${fmtTime(m.timestamp)}</span></div>
      ${renderBlocks(m.blocks)}
    </div>`;
  }).join("");
}

function approvalHTML(pane, status, info) {
  if (status !== "waiting") return "";
  const options = pane?.options || [];
  const live = !!(info?.live || info?.attachable);
  const buttons = options.map((o) => `<button class="btn small" data-action="approve" data-key="${esc(o.key)}">${esc(o.key)} · ${esc(o.label)}</button>`).join("");
  const action = buttons
    ? `<div class="approval-options">${buttons}</div>`
    : (live ? `<div class="approval-options"><button class="btn small" data-action="terminal">打开原始终端处理</button></div>`
      : `<div class="approval-body">这个会话不是在 neutrino 的 tmux 中启动的，只能读取；请回到原始终端处理。</div>`);
  return `<div class="approval" id="approval">
    <div class="approval-title">⚠ 需要你确认</div>
    <div class="approval-body">Claude 正在终端里等待你的选择。选择会以按键发到原始终端。</div>
    ${action}
    <details style="margin-top:10px"><summary class="small muted">查看终端屏幕</summary><div class="approval-pane">${esc(pane?.text || "读取屏幕失败，请打开终端。")}</div></details>
  </div>`;
}

function sessionHeaderHTML(info) {
  const live = info.live || info.attachable;
  // A session with no transcript cannot be resumed: Claude has nothing to load.
  const canResume = !live && info.resumable !== false && !["running", "waiting", "offline"].includes(info.status);
  const noTranscript = info.resumable === false;
  return `<div class="session-header" id="session-header">
    <div class="session-header-main">
      <h1>${esc(info.title || "会话")}</h1>
      <div class="session-sub">
        <span id="session-status" class="status ${statusClass(info.status)}">${statusText(info.status)}</span>
        ${info.cwd ? `<span class="cwd">${esc(info.cwd)}</span>` : ""}
        ${info.model ? `<span class="chip">${esc(info.model)}</span>` : ""}
      </div>
    </div>
    <div class="session-actions">
      ${live ? `<button class="btn small" data-action="terminal">${icons.terminal} 终端</button>` : (canResume ? `<button class="btn small" data-action="resume">继续</button>` : `<span class="chip">${noTranscript ? "无对话记录" : "只读"}</span>`)}
      ${live ? `<button class="btn small danger" data-action="stop">停止</button>` : ""}
    </div>
  </div>`;
}

function composerHTML(info) {
  const live = info.live || info.attachable;
  const waiting = info.status === "waiting";
  const disabled = !live || waiting;
  const placeholder = live
    ? (waiting ? "等待确认中，请先处理上方选项" : "输入消息…")
    : (info.resumable === false ? "此会话没有对话记录，无法继续" : "会话已结束，点「继续」恢复");
  return `<div class="composer-wrap">
    <form class="composer" data-form="composer">
      <textarea id="composer-input" rows="1" placeholder="${placeholder}" ${disabled ? "disabled" : ""}></textarea>
      <button class="send-btn" type="submit" ${disabled ? "disabled" : ""}>↑</button>
    </form>
    <div class="composer-note ${waiting ? "" : "offline"}" id="composer-note">${waiting ? "等待你确认：使用上方按钮或打开终端，Claude 不会自动选择。" : (live ? "Enter 发送 · Shift+Enter 换行" : "会话未运行")}</div>
    <div class="keys">
      ${["Esc", "Tab", "↑", "↓", "Enter", "C-c", "1", "2", "3", "y", "n"].map((k) => {
        const key = { "↑": "Up", "↓": "Down", "Ctrl-C": "C-c", "C-c": "C-c" }[k] || k;
        return `<button class="key" data-action="key" data-key="${esc(key)}" ${live ? "" : "disabled"}>${esc(k)}</button>`;
      }).join("")}
    </div>
  </div>`;
}

async function renderSession(nodeId, id) {
  const info = await loadSession(nodeId, id);
  let messages = [];
  let messagesError = "";
  try {
    const data = await api(`/api/sessions/${encodeURIComponent(nodeId)}/${encodeURIComponent(id)}/messages?limit=200`);
    messages = data.messages || [];
  } catch (e) {
    messagesError = e.message || "读取失败";
    messages = [];
  }
  let pane = null;
  if (info.status === "waiting") {
    pane = await api(`/api/sessions/${encodeURIComponent(nodeId)}/${encodeURIComponent(id)}/pane`).catch(() => null);
  }
  S.session = { nodeId, id, info, messages, pane, signature: messageSignature(messages), tick: 0 };
  shell("sessions", `
    <div class="session-page">
      <div class="backline" data-nav="#/sessions/${encodeURIComponent(info.node_id)}">${icons.back} ${esc(info.node_name || info.node_id)}</div>
      ${sessionHeaderHTML(info)}
      <div id="approval-slot">${approvalHTML(pane, info.status, info)}</div>
      <div class="terminal-panel hidden" id="terminal-panel">
        <div class="terminal-head"><span class="tool-name">terminal</span><span class="grow"></span>
          <button class="btn small ghost" data-action="terminal">收起</button></div>
        <div class="terminal-host" id="terminal-host"></div>
        <div class="terminal-hint">完整 tmux 终端；Esc / 方向键 / 数字键都可以用。</div>
      </div>
      ${messagesError ? `<div class="error-box" style="margin-top:12px">消息读取失败：${esc(messagesError)}（节点可能离线，可稍后刷新或直接 SSH）</div>` : ""}
      <div class="messages" id="messages">${renderMessagesHTML(messages, info)}</div>
      ${composerHTML(info)}
    </div>`);
  const box = document.getElementById("messages");
  if (box) box.scrollTop = box.scrollHeight;
  attachComposer();
  startPolling();
}

function attachComposer() {
  const input = document.getElementById("composer-input");
  if (!input) return;
  input.addEventListener("input", () => {
    input.style.height = "auto";
    input.style.height = Math.min(160, input.scrollHeight) + "px";
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      input.form.requestSubmit();
    }
  });
}

function startPolling() {
  if (S.poll) clearInterval(S.poll);
  S.poll = setInterval(() => { refreshSession().catch(() => {}); }, 2000);
}

async function refreshSession() {
  // Background tabs and locked phones pause polling; the interval keeps
  // running and onPageVisible() refreshes immediately when the page returns.
  if (document.visibilityState === "hidden") return;
  if (!S.session || S.pollBusy) return;
  const current = S.session;
  const onPage = location.hash.includes(`/s/${encodeURIComponent(current.nodeId)}/${encodeURIComponent(current.id)}`);
  if (!onPage) { clearInterval(S.poll); S.poll = null; return; }
  S.pollBusy = true;
  try {
    const data = await api(`/api/sessions/${encodeURIComponent(current.nodeId)}/${encodeURIComponent(current.id)}/messages?limit=200`);
    const messages = data.messages || [];
    const sig = messageSignature(messages);
    if (sig !== current.signature) {
      current.signature = sig;
      current.messages = messages;
      const box = document.getElementById("messages");
      if (box) {
        const nearBottom = box.scrollHeight - box.scrollTop - box.clientHeight < 120;
        box.innerHTML = renderMessagesHTML(messages, current.info);
        if (nearBottom) box.scrollTop = box.scrollHeight;
      }
    }
    current.tick++;
    if (current.tick % 3 === 0) {
      const list = await api("/api/sessions?node=" + encodeURIComponent(current.nodeId));
      const found = (list.sessions || []).find((s) => s.id === current.id);
      if (found) {
        const prev = current.info.status;
        current.info = { ...current.info, ...found, node_id: current.nodeId };
        const header = document.getElementById("session-header");
        if (header && (prev !== current.info.status || current.tick % 6 === 0)) {
          header.outerHTML = sessionHeaderHTML(current.info);
        }
        updateComposerState();
        if (current.info.status === "waiting") {
          const pane = await api(`/api/sessions/${encodeURIComponent(current.nodeId)}/${encodeURIComponent(current.id)}/pane`).catch(() => null);
          const slot = document.getElementById("approval-slot");
          if (slot) slot.innerHTML = approvalHTML(pane, current.info.status, current.info);
        } else {
          const slot = document.getElementById("approval-slot");
          if (slot) slot.innerHTML = "";
        }
      }
    }
  } finally {
    S.pollBusy = false;
  }
}

function updateComposerState() {
  if (!S.session) return;
  const note = document.getElementById("composer-note");
  const input = document.getElementById("composer-input");
  const send = document.querySelector(".send-btn");
  const live = S.session.info.live || S.session.info.attachable;
  const waiting = S.session.info.status === "waiting";
  if (input) {
    input.disabled = !live || waiting;
    input.placeholder = live
      ? (waiting ? "等待确认中，请先处理上方选项" : "输入消息…")
      : (S.session.info.resumable === false ? "此会话没有对话记录，无法继续" : "会话已结束，点「继续」恢复");
  }
  if (send) send.disabled = !live || waiting;
  if (note) {
    note.className = "composer-note " + (waiting ? "" : "offline");
    note.textContent = waiting
      ? "等待你确认：使用上方按钮或打开终端，Claude 不会自动选择。"
      : (live ? "Enter 发送 · Shift+Enter 换行" : "会话未运行");
  }
}

async function sendMessage(text) {
  if (!S.session) return;
  text = text.trim();
  if (!text) return;
  if (S.session.info.status === "waiting") { toast("请先处理确认选项"); return; }
  await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/input`, {
    method: "POST", body: { text },
  });
  const input = document.getElementById("composer-input");
  if (input) { input.value = ""; input.style.height = "auto"; }
  setTimeout(() => refreshSession().catch(() => {}), 400);
}

async function sendKey(key) {
  if (!S.session) return;
  await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/keys`, {
    method: "POST", body: { key },
  });
  setTimeout(() => refreshSession().catch(() => {}), 500);
}

function initTerminal() {
  if (!S.session) return;
  const host = document.getElementById("terminal-host");
  if (!host) return;
  if (S.terminal) return;
  const term = new Terminal({
    cursorBlink: true,
    fontSize: 12,
    fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, "Liberation Mono", monospace',
    scrollback: 5000,
    theme: {
      background: "#060a0b", foreground: "#d7e5e2", cursor: "#3ddcbf",
      selectionBackground: "#1f4a44", black: "#0b0f10", red: "#ff7373", green: "#3ddcbf",
      yellow: "#ffbc55", blue: "#6fb7ff", magenta: "#d49bff", cyan: "#63e6d2", white: "#e7f0ef",
      brightBlack: "#5f7370", brightWhite: "#ffffff",
    },
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  term.open(host);
  fit.fit();
  const wsURL = `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}/ws/terminal?node=${encodeURIComponent(S.session.nodeId)}&session=${encodeURIComponent(S.session.id)}`;
  const state = {
    term, fit, ro: null, resize: null, ws: null,
    url: wsURL, attempt: 0, generation: 0, timer: null,
    everConnected: false, closed: false,
  };
  term.onData((data) => {
    const ws = state.ws;
    if (!ws || ws.readyState !== WebSocket.OPEN) return;
    const bytes = new TextEncoder().encode(data);
    ws.send(JSON.stringify({ type: "input", payload: b64encode(bytes) }));
  });
  const resize = () => {
    if (S.terminal !== state) return;
    try { fit.fit(); } catch (_) {}
    const ws = state.ws;
    if (ws && ws.readyState === WebSocket.OPEN) {
      ws.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
    }
  };
  state.resize = resize;
  const ro = new ResizeObserver(() => {
    const panel = document.getElementById("terminal-panel");
    if (!panel || panel.classList.contains("hidden")) return;
    resize();
  });
  ro.observe(host);
  state.ro = ro;
  S.terminal = state;
  // Kept on state so cleanup() can remove it: re-entering a session must not
  // keep stacking window resize handlers.
  window.addEventListener("resize", resize);
  openTerminalSocket(state);
  setTimeout(resize, 120);
}

// openTerminalSocket owns one WebSocket at a time and reconnects with backoff
// until the session ends (terminal_closed) or the page is left (cleanup).
function openTerminalSocket(state) {
  if (!state || S.terminal !== state || state.closed) return;
  if (state.timer) { clearTimeout(state.timer); state.timer = null; }
  const current = state.ws;
  if (current && (current.readyState === WebSocket.CONNECTING || current.readyState === WebSocket.OPEN)) return;

  const gen = ++state.generation;
  const ws = new WebSocket(state.url);
  state.ws = ws;
  ws.onopen = () => {
    if (S.terminal !== state || state.closed || gen !== state.generation) {
      try { ws.close(); } catch (_) {}
      return;
    }
    state.attempt = 0;
    try { state.fit.fit(); } catch (_) {}
    // tmux attach repaints the current screen, so only announce reconnects.
    if (state.everConnected) state.term.write("\r\n\x1b[90m[reconnected]\x1b[0m\r\n");
    state.everConnected = true;
    ws.send(JSON.stringify({ type: "resize", cols: state.term.cols, rows: state.term.rows }));
    try { state.term.focus(); } catch (_) {}
  };
  ws.onmessage = (ev) => {
    if (S.terminal !== state || gen !== state.generation) return;
    let env;
    try { env = JSON.parse(ev.data); } catch (_) { return; }
    if (env.type === "terminal_data") state.term.write(b64decode(env.payload));
    else if (env.type === "terminal_error") state.term.write(`\r\n\x1b[31m[terminal] ${env.error}\x1b[0m\r\n`);
    else if (env.type === "terminal_closed") {
      state.closed = true;
      state.term.write("\r\n\x1b[90m[terminal closed]\x1b[0m\r\n");
    }
  };
  ws.onclose = () => {
    // Old sockets and late events after cleanup must never schedule a retry.
    if (S.terminal !== state || gen !== state.generation || state.closed) return;
    const delay = nextReconnectDelay(state.attempt);
    state.attempt++;
    const secs = Math.max(1, Math.round(delay / 1000));
    state.term.write(`\r\n\x1b[90m[disconnected — reconnecting in ${secs}s…]\x1b[0m\r\n`);
    // Do not reconnect while the page is hidden (locked phone / background
    // tab); onPageVisible() retries immediately with a fresh backoff.
    if (document.visibilityState === "hidden") return;
    state.timer = setTimeout(() => {
      state.timer = null;
      openTerminalSocket(state);
    }, delay);
  };
}

function onPageHidden() {
  // A phone that locks mid-backoff would otherwise keep waking up to retry.
  const t = S.terminal;
  if (t && t.timer) {
    clearTimeout(t.timer);
    t.timer = null;
  }
}

function onPageVisible() {
  const t = S.terminal;
  if (t && !t.closed) {
    if (t.timer) { clearTimeout(t.timer); t.timer = null; }
    const live = t.ws && (t.ws.readyState === WebSocket.CONNECTING || t.ws.readyState === WebSocket.OPEN);
    if (!live) {
      // Resume at the first backoff step instead of the last one.
      t.attempt = 0;
      openTerminalSocket(t);
    }
  }
  if (S.me) refreshSession().catch(() => {});
}

function toggleTerminal() {
  if (!S.session) return;
  const info = S.session.info;
  if (!info.live && !info.attachable) { toast("会话未运行"); return; }
  const panel = document.getElementById("terminal-panel");
  if (!panel) return;
  panel.classList.toggle("hidden");
  if (!panel.classList.contains("hidden")) {
    if (!S.terminal) initTerminal();
    setTimeout(() => {
      const term = S.terminal;
      if (!term) return;
      try { term.fit.fit(); } catch (_) {}
      try {
        if (term.ws && term.ws.readyState === WebSocket.OPEN) {
          term.ws.send(JSON.stringify({ type: "resize", cols: term.term.cols, rows: term.term.rows }));
        }
      } catch (_) {}
      try { term.term.focus(); } catch (_) {}
    }, 80);
  }
}

async function openNewSession(nodeId = "") {
  const nodes = S.summary?.nodes || [];
  if (!nodes.length) { toast("请先接入一台机器"); return; }
  const cwds = [...new Set(allSessions().map((s) => s.cwd).filter(Boolean))].slice(0, 30);
  const options = nodes.map((n) => `<option value="${esc(n.id)}" ${n.id === nodeId ? "selected" : ""}>${esc(n.name)}${n.online ? "" : "（离线）"}</option>`).join("");
  openSheet(`
    <div class="sheet-head"><h2>新建会话</h2><span class="grow"></span><button class="btn small ghost" data-action="closeSheet">关闭</button></div>
    <form data-form="newSession">
      <div class="field"><label>机器</label><select name="node" required>${options}</select></div>
      <div class="field"><label>项目目录</label>
        <input name="cwd" list="cwd-list" placeholder="/home/you/project" required>
        <datalist id="cwd-list">${cwds.map((c) => `<option value="${esc(c)}">`).join("")}</datalist>
        <div class="hint">必须是该机器允许的目录。默认允许用户 home 下的路径。</div>
      </div>
      <div class="field"><label>首条提示词（可选）</label><textarea name="prompt" placeholder="把今天要做的事交给 Claude…"></textarea></div>
      <div class="form-row">
        <div class="field"><label>模型</label><select name="model"><option value="">跟随机器配置</option><option value="sonnet">sonnet</option><option value="opus">opus</option><option value="haiku">haiku</option></select></div>
        <div class="field"><label>权限</label><select name="permission_mode"><option value="">默认</option><option value="acceptEdits">自动接受编辑</option><option value="plan">计划模式</option><option value="manual">手动确认</option><option value="dontAsk">不询问</option><option value="auto">自动</option><option value="bypassPermissions">跳过权限（危险）</option></select></div>
      </div>
      <div class="sheet-actions"><button class="btn ghost" type="button" data-action="closeSheet">取消</button><button class="btn primary" type="submit">启动</button></div>
    </form>`);
}

function openSheet(html) {
  document.querySelectorAll(".sheet-backdrop").forEach((n) => n.remove());
  const wrap = document.createElement("div");
  wrap.className = "sheet-backdrop";
  wrap.dataset.action = "closeSheet";
  wrap.innerHTML = `<div class="sheet fade">${html}</div>`;
  root.appendChild(wrap);
}

async function enroll() {
  try {
    const data = await api("/api/enroll-codes", { method: "POST", body: {} });
    openSheet(`
      <div class="sheet-head"><h2>接入机器</h2><span class="grow"></span><button class="btn small ghost" data-action="closeSheet">关闭</button></div>
      <p class="small muted">在目标机器上执行下面这条命令。接入码 10 分钟内有效，只能使用一次。</p>
      <div class="enroll-box"><div class="enroll-code">${esc(data.code)}</div>
        <div class="enroll-cmd" id="enroll-cmd">${esc(data.install_command)}</div>
        <div class="copy-line"><button class="btn small" data-action="copy" data-copy-target="enroll-cmd">复制命令</button></div>
      </div>
      <div class="hint muted small" style="margin-top:10px">安装后 node 会以你的 Unix 用户运行，并使用该用户的 Claude 会话与 tmux；不会以 root 运行。</div>`);
  } catch (e) { toast(e.message); }
}

async function copyTarget(id) {
  const el = document.getElementById(id);
  if (!el) return;
  try {
    await navigator.clipboard.writeText(el.textContent.trim());
    toast("已复制");
  } catch (_) { toast("复制失败，请手动选择"); }
}

function reportMetaLine(rep) {
  if (!rep) return "";
  if (rep.generated_by) return `由 ${esc(rep.generated_by)} 的 Claude 生成${rep.model ? ` · ${esc(rep.model)}` : ""}`;
  return rep.markdown ? "事实草稿（未调用大模型）" : "";
}

function reportFormValues() {
  return {
    template: document.getElementById("report-template")?.value || "",
    prompt: document.getElementById("report-prompt")?.value || "",
    node_id: document.getElementById("report-node")?.value || "",
    model: document.getElementById("report-model")?.value || "",
  };
}

// AI reports run as a background job on the hub; poll until it settles so a
// slow proxy or a screen lock cannot kill the request.
async function waitReportJob(id, box) {
  const started = Date.now();
  for (;;) {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    const job = await api(`/api/reports/jobs/${encodeURIComponent(id)}`);
    if (job.status === "done" && job.report) return job.report;
    if (job.status === "error") throw new Error(job.error || "生成失败");
    if (Date.now() - started > 5 * 60 * 1000) throw new Error("生成超时，请稍后重试");
    if (box) {
      const secs = Math.round((Date.now() - started) / 1000);
      box.innerHTML = `<div class="loading">Claude 正在按模板成稿…已等待 ${secs} 秒，通常需要 30–90 秒。</div>`;
    }
  }
}

async function renderReports() {
  let reports = [];
  let settings = { template: "", prompt: "", node_id: "", model: "" };
  await Promise.all([
    api("/api/reports").then((d) => { reports = d.reports || []; }).catch(() => {}),
    api("/api/reports/settings").then((d) => { settings = { ...settings, ...d }; }).catch(() => {}),
  ]);
  if (!S.summary) await loadSummary().catch(() => {});
  S.reports = reports;
  const today = new Date().toLocaleDateString("sv-SE");
  const selected = reports.find((r) => r.date === S.reportDate) || reports[0] || null;
  S.reportRaw = selected?.markdown || "";
  S.reportDate = selected?.date || "";
  const nodes = S.summary?.nodes || [];
  const nodeOptions = [
    `<option value="">不调用 Claude（只生成事实草稿）</option>`,
    ...nodes.map((n) => `<option value="${esc(n.id)}" ${n.id === settings.node_id ? "selected" : ""}>${esc(n.name)}${n.online ? "" : "（离线）"}</option>`),
  ].join("");
  const options = reports.map((r) => `<option value="${esc(r.date)}" ${r.date === selected?.date ? "selected" : ""}>${esc(r.date)}</option>`).join("");
  shell("reports", `
    <div class="page-head"><div class="grow"><div class="eyebrow">跨机器</div><h1>日报</h1><p>先在机器上提取事实，再让任意一台机器的 Claude Code 按你的模板成稿。</p></div></div>
    <details class="report-config" open>
      <summary>生成设置 · 模板 / 消息 / 机器</summary>
      <div class="form-row">
        <div class="field"><label>用哪台机器上的 Claude Code</label>
          <select id="report-node">${nodeOptions}</select>
          <div class="hint">无工具模式运行，不写入会话记录；不选则只生成事实草稿。</div>
        </div>
        <div class="field"><label>模型</label>
          <select id="report-model">
            <option value="" ${settings.model ? "" : "selected"}>跟随机器配置</option>
            <option value="sonnet" ${settings.model === "sonnet" ? "selected" : ""}>sonnet</option>
            <option value="opus" ${settings.model === "opus" ? "selected" : ""}>opus</option>
            <option value="haiku" ${settings.model === "haiku" ? "selected" : ""}>haiku</option>
          </select>
        </div>
      </div>
      <div class="field"><label>日报模板（Markdown，可用 {{date}}）</label>
        <textarea class="report-editor" id="report-template" placeholder="# 工作日报 · {{date}}">${esc(settings.template || "")}</textarea>
      </div>
      <div class="field"><label>额外消息 / 要求（可选）</label>
        <textarea id="report-prompt" placeholder="例如：按项目归类，突出风险和明天计划，语气简洁；不要出现“今天”。">${esc(settings.prompt || "")}</textarea>
      </div>
      <div class="copy-line"><button class="btn small ghost" data-action="reportSaveSettings">保存设置</button></div>
    </details>
    <div class="report-toolbar">
      <input id="report-date" type="date" value="${esc(today)}">
      <button class="btn primary" data-action="reportGenerate">生成</button>
      <select id="report-select" ${reports.length ? "" : "disabled"}><option value="">${reports.length ? "" : "暂无历史日报"}</option>${options}</select>
      <span class="grow"></span>
      <button class="btn small" data-action="reportEdit">编辑</button>
      <button class="btn small" data-action="reportDownload">下载 .md</button>
      <button class="btn small" data-action="reportCopy">复制</button>
    </div>
    <div class="report-meta small muted" id="report-meta">${reportMetaLine(selected)}</div>
    <div class="report" id="report-body">${selected ? md(selected.markdown) : `<div class="empty">还没有日报。选好机器、调整模板，点生成。</div>`}</div>`);
  const sel = document.getElementById("report-select");
  if (sel) {
    sel.addEventListener("change", async () => {
      const rep = (S.reports || []).find((r) => r.date === sel.value);
      if (!rep) return;
      S.reportRaw = rep.markdown;
      S.reportDate = rep.date;
      const meta = document.getElementById("report-meta");
      if (meta) meta.innerHTML = reportMetaLine(rep);
      document.getElementById("report-body").innerHTML = md(rep.markdown);
    });
  }
}

function editReport() {
  if (!S.reportDate) { toast("先生成一份日报"); return; }
  const body = document.getElementById("report-body");
  if (!body) return;
  body.innerHTML = `<textarea class="report-editor" id="report-editor">${esc(S.reportRaw)}</textarea>
    <div class="sheet-actions"><button class="btn ghost" data-action="reportCancel">取消</button><button class="btn primary" data-action="reportSave">保存</button></div>`;
}

async function renderInbox() {
  const data = await api("/api/inbox");
  const notes = data.notifications || [];
  S.unread = data.unread || 0;
  const rows = notes.length ? notes.map((n) => `
    <div class="inbox-item ${n.read ? "" : "unread"}" data-action="openNotification" data-node="${esc(n.node_id || "")}" data-session="${esc(n.session_id || "")}" data-id="${esc(n.id)}">
      <div class="inbox-icon">${n.kind === "done" ? "✓" : "!"}</div>
      <div class="inbox-main">
        <div class="inbox-title">${esc(n.title)} ${n.session_title ? `<span class="muted">· ${esc(n.session_title)}</span>` : ""}</div>
        <div class="inbox-body">${esc(n.body)}</div>
        <div class="inbox-meta"><span>${esc(n.node_name || n.node_id || "")}</span><span>${ago(n.created_at)}</span>${n.read ? "" : `<span class="chip accent">未读</span>`}</div>
      </div>
    </div>`).join("") : `<div class="empty">暂时没有通知。Claude 需要你或任务完成时会出现在这里。</div>`;
  shell("home", `
    <div class="page-head"><div class="grow"><div class="eyebrow">收件箱</div><h1>通知</h1><p>来自所有机器的等待确认与完成提醒。</p></div></div>
    <div class="inbox-list">${rows}</div>`);
}

function versionLabel(v) {
  return esc(String(v || "dev").replace(/^v/, ""));
}

async function loadVersionPanel(force = false) {
  const hubBox = document.getElementById("hub-version");
  const nodeBox = document.getElementById("node-versions");
  if (!hubBox) return;
  hubBox.innerHTML = `<div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">正在检查更新…</div></div>`;
  let data;
  try {
    data = await api("/api/update" + (force ? "?refresh=1" : ""));
  } catch (e) {
    hubBox.innerHTML = `<div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">检查更新失败：${esc(e.message)}</div></div>`;
    return;
  }
  const hub = data.hub || {};
  const latest = hub.latest || "";
  const chip = hub.available
    ? `<span class="chip accent">可升级到 ${versionLabel(latest)}</span>`
    : (hub.dev ? `<span class="chip">开发构建</span>` : (latest ? `<span class="chip">最新</span>` : ""));
  const detail = [
    hub.commit ? `commit ${esc(hub.commit)}` : "",
    latest ? `最新 ${versionLabel(latest)}` : "未获取到发布版本",
    hub.checked_at ? `检查于 ${ago(Date.parse(hub.checked_at))}` : "",
    data.repo ? `releases: ${esc(data.repo)}` : "",
  ].filter(Boolean).join(" · ");
  const errLine = data.error ? `<div class="settings-item-desc">检查更新失败：${esc(data.error)}</div>` : "";
  hubBox.innerHTML = `<div class="settings-item-main">
      <div class="settings-item-title">hub ${versionLabel(hub.current)} ${chip}</div>
      <div class="settings-item-desc">${detail}</div>
      ${errLine}
    </div>
    <div class="copy-line">
      <button class="btn small" data-action="checkUpdate">检查更新</button>
      ${hub.available ? `<button class="btn small primary" data-action="upgradeHub">升级并重启</button>` : ""}
    </div>`;
  if (!nodeBox) return;
  const nodes = data.nodes || [];
  const rows = nodes.map((n) => {
    const tags = [
      n.online ? "" : `<span class="chip">离线</span>`,
      n.auto_update ? `<span class="chip accent">自动升级</span>` : "",
      n.update_available ? `<span class="chip warn">可升级到 ${versionLabel(latest)}</span>` : "",
      !n.binary_available && n.update_available ? `<span class="chip danger">hub 无该平台二进制</span>` : "",
    ].filter(Boolean).join(" ");
    const canUpgrade = n.update_available && n.online && n.binary_available;
    return `<div class="settings-item">
        <div class="settings-item-main">
          <div class="settings-item-title">${esc(n.name)} ${versionLabel(n.version)} ${tags}</div>
          <div class="settings-item-desc">${esc(n.os || "")}/${esc(n.arch || "")}${n.last_seen ? ` · 最近在线 ${ago(n.last_seen)}` : ""}</div>
        </div>
        ${canUpgrade ? `<button class="btn small primary" data-action="upgradeNode" data-node="${esc(n.id)}" data-name="${esc(n.name)}">升级</button>` : ""}
      </div>`;
  }).join("");
  nodeBox.innerHTML = nodes.length ? rows : `<div class="settings-item"><div class="settings-item-main"><div class="settings-item-desc">还没有接入机器。</div></div></div>`;
}

async function waitHubRestart(previousVersion) {
  const deadline = Date.now() + 30 * 1000;
  while (Date.now() < deadline) {
    await new Promise((resolve) => setTimeout(resolve, 1500));
    try {
      const res = await fetch("/healthz", { cache: "no-store" });
      if (!res.ok) continue;
      const data = await res.json();
      if (!previousVersion || data.version !== previousVersion) return true;
    } catch (_) {}
  }
  return false;
}

async function renderSettings() {
  const nodes = S.summary?.nodes || [];
  const online = nodes.filter((n) => n.online).length;
  shell("settings", `
    <div class="page-head"><div class="grow"><div class="eyebrow">自托管</div><h1>我的</h1><p>单用户 · 自托管 · 会话不离开机器。</p></div></div>
    <div class="settings-group">
      <h2>机器</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">${nodes.length} 台机器，${online} 台在线</div><div class="settings-item-desc">${esc(S.config?.public_url || location.origin)}</div></div><button class="btn small primary" data-action="enroll">接入机器</button></div>
      ${nodes.map((n) => `<div class="settings-item"><span class="dot ${nodeDot(n)}"></span><div class="settings-item-main"><div class="settings-item-title">${esc(n.name)}</div><div class="settings-item-desc">${esc(nodeSummaryLine(n))}</div></div><span class="small muted">${n.online ? "在线" : "离线"}</span></div>`).join("")}
    </div>
    <div class="settings-group">
      <h2>通知</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">推送通知</div><div class="settings-item-desc">${S.pushEnabled ? "已启用浏览器推送" : "启用后，等待确认和任务完成会推到这台设备。"}</div></div><button class="btn small" data-action="enablePush">${S.pushEnabled ? "已启用" : "启用"}</button></div>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">通知通道</div><div class="settings-item-desc">Web Push（iOS 需添加到主屏幕）· 可选 Bark webhook 在 hub 配置中设置。</div></div></div>
    </div>
    <div class="settings-group">
      <h2>版本与升级</h2>
      <div class="settings-item" id="hub-version"><div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">正在检查更新…</div></div></div>
      <div id="node-versions"></div>
    </div>
    <div class="settings-group">
      <h2>关于</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">neutrino ${esc(S.config?.version || "")}</div><div class="settings-item-desc">一个 neu 二进制：hub + node + CLI。数据只存在你的机器上。</div></div></div>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">登录设备</div><div class="settings-item-desc">当前浏览器已登录为 admin。退出后需要密码重新登录。</div></div><button class="btn small danger" data-action="logout">退出</button></div>
    </div>`);
  loadVersionPanel();
}

async function enablePush() {
  try {
    if (!("serviceWorker" in navigator) || !("PushManager" in window)) {
      throw new Error("此浏览器不支持 Web Push（iOS 需先添加到主屏幕）");
    }
    const key = await api("/api/push/key");
    if (!key.public_key) throw new Error("hub 尚未生成 VAPID 密钥");
    const reg = await navigator.serviceWorker.ready;
    const permission = await Notification.requestPermission();
    if (permission !== "granted") throw new Error("通知权限未授予");
    const sub = await reg.pushManager.subscribe({
      userVisibleOnly: true,
      applicationServerKey: urlBase64ToUint8Array(key.public_key),
    });
    const json = sub.toJSON();
    await api("/api/push/subscribe", {
      method: "POST",
      body: { endpoint: json.endpoint, keys: { p256dh: json.keys.p256dh, auth: json.keys.auth } },
    });
    S.pushEnabled = true;
    toast("推送已启用");
    renderSettings();
  } catch (e) { toast(e.message); }
}

function urlBase64ToUint8Array(base64String) {
  const padding = "=".repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, "+").replace(/_/g, "/");
  const raw = atob(base64);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

const ACTIONS = {
  closeSheet: (el, e) => {
    if (el.classList.contains("sheet-backdrop") && e.target !== el) return;
    el.closest(".sheet-backdrop")?.remove();
  },
  reload: () => location.reload(),
  logout: async () => {
    await api("/api/logout", { method: "POST", body: {} }).catch(() => {});
    S.me = null;
    showLogin("已退出");
  },
  enroll: () => enroll(),
  copy: (el) => copyTarget(el.dataset.copyTarget),
  newSession: (el) => openNewSession(el.dataset.node || ""),
  terminal: () => toggleTerminal(),
  resume: async () => {
    if (!S.session) return;
    try {
      await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/resume`, { method: "POST", body: {} });
      toast("已恢复");
      await loadSummary();
      route();
    } catch (e) { toast(e.message); }
  },
  stop: async () => {
    if (!S.session || !confirm("停止这个会话？transcript 会保留，可稍后继续。")) return;
    try {
      await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/stop`, { method: "POST", body: {} });
      toast("已停止");
      route();
    } catch (e) { toast(e.message); }
  },
  key: (el) => sendKey(el.dataset.key).catch((e) => toast(e.message)),
  approve: (el) => sendKey(el.dataset.key).catch((e) => toast(e.message)),
  reportGenerate: async (el) => {
    const date = document.getElementById("report-date")?.value || new Date().toLocaleDateString("sv-SE");
    const values = reportFormValues();
    const box = document.getElementById("report-body");
    const previous = box ? box.innerHTML : "";
    if (el) el.disabled = true;
    if (box) box.innerHTML = `<div class="loading">正在提取各机器的事实，并让 Claude 按模板成稿…通常需要 30–90 秒。</div>`;
    try {
      let rep = await api("/api/reports/generate", {
        method: "POST",
        body: { date, node: values.node_id, template: values.template, prompt: values.prompt, model: values.model },
      });
      if (rep.job_id) rep = await waitReportJob(rep.job_id, box);
      S.reportRaw = rep.markdown || "";
      S.reportDate = rep.date;
      if (S.reports && !S.reports.some((r) => r.date === rep.date)) S.reports.unshift(rep);
      if (box) box.innerHTML = md(rep.markdown);
      const meta = document.getElementById("report-meta");
      if (meta) meta.innerHTML = reportMetaLine(rep);
      const sel = document.getElementById("report-select");
      if (sel) {
        if (![...sel.options].some((o) => o.value === rep.date)) sel.add(new Option(rep.date, rep.date), 0);
        sel.value = rep.date;
        sel.disabled = false;
      }
      toast(rep.generated_by ? `已由 ${rep.generated_by} 的 Claude 生成` : "已生成事实草稿");
    } catch (e) {
      if (box) box.innerHTML = `<div class="error-box">生成失败：${esc(e.message)}</div>` + previous;
      toast("生成失败");
    } finally {
      if (el) el.disabled = false;
    }
  },
  checkUpdate: () => loadVersionPanel(true),
  upgradeHub: async () => {
    if (!confirm("升级 hub 并自动重启？正在运行的任务会中断，页面会自动重连。")) return;
    try {
      const res = await api("/api/update/apply", { method: "POST", body: {} });
      toast(`正在升级到 ${res.version} 并重启…`);
      const ok = await waitHubRestart(res.previous);
      if (ok) { toast("hub 已升级，刷新页面"); location.reload(); }
      else toast("hub 未在 30 秒内重启，请手动检查服务");
    } catch (e) { toast(e.message); }
  },
  upgradeNode: async (el) => {
    const id = el.dataset.node;
    const name = el.dataset.name || "节点";
    if (!confirm(`升级 ${name} 的 neu 到最新版本？节点会自动重启，tmux 会话不受影响。`)) return;
    el.disabled = true;
    try {
      const res = await api(`/api/nodes/${encodeURIComponent(id)}/update`, { method: "POST", body: {} });
      toast(`${res.node} 正在升级到 ${res.version}…`);
      setTimeout(() => { loadVersionPanel(true); loadSummary().catch(() => {}); }, 4000);
    } catch (e) {
      toast(e.message);
    } finally {
      el.disabled = false;
    }
  },
  reportSaveSettings: async () => {
    try {
      await api("/api/reports/settings", { method: "PUT", body: reportFormValues() });
      toast("设置已保存");
    } catch (e) { toast(e.message); }
  },
  reportCopy: async () => {
    if (!S.reportRaw) { toast("先生成一份日报"); return; }
    try { await navigator.clipboard.writeText(S.reportRaw); toast("已复制 Markdown"); }
    catch (_) { toast("复制失败"); }
  },
  reportEdit: () => editReport(),
  reportCancel: () => renderReports(),
  reportSave: async () => {
    const editor = document.getElementById("report-editor");
    if (!editor || !S.reportDate) return;
    try {
      await api(`/api/reports/${encodeURIComponent(S.reportDate)}`, {
        method: "PUT", body: { markdown: editor.value },
      });
      S.reportRaw = editor.value;
      toast("已保存");
      await renderReports();
    } catch (e) { toast(e.message); }
  },
  reportDownload: () => {
    if (!S.reportRaw) { toast("先生成一份日报"); return; }
    const blob = new Blob([S.reportRaw], { type: "text/markdown;charset=utf-8" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `neutrino-report-${S.reportDate || "draft"}.md`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  },
  openNotification: async (el) => {
    const { id, node, session } = el.dataset;
    if (id) api(`/api/inbox/${encodeURIComponent(id)}/read`, { method: "POST", body: {} }).catch(() => {});
    await loadSummary().catch(() => {});
    await loadBadge();
    if (node && session) location.hash = `#/s/${encodeURIComponent(node)}/${encodeURIComponent(session)}`;
    else location.hash = "#/inbox";
  },
  enablePush: () => enablePush(),
};

const FORMS = {
  login: async (form, e) => {
    e.preventDefault();
    const error = document.getElementById("login-error");
    try {
      const res = await fetch("/api/login", {
        method: "POST", headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ password: form.password.value }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || "登录失败");
      error.textContent = "";
      await boot();
    } catch (err) {
      if (error) error.textContent = err.message;
    }
  },
  composer: async (form, e) => {
    e.preventDefault();
    const input = document.getElementById("composer-input");
    if (!input) return;
    try { await sendMessage(input.value); } catch (err) { toast(err.message); }
  },
  newSession: async (form, e) => {
    e.preventDefault();
    const node = form.node.value;
    const cwd = form.cwd.value.trim();
    const prompt = form.prompt.value;
    const model = form.model.value;
    const permission = form.permission_mode.value;
    if (permission === "bypassPermissions" && !confirm("跳过权限会允许 Claude 执行任意命令，确定？")) return;
    try {
      const info = await api("/api/sessions", {
        method: "POST",
        body: { node, cwd, prompt, model, permission_mode: permission },
      });
      document.querySelectorAll(".sheet-backdrop").forEach((n) => n.remove());
      await loadSummary();
      location.hash = `#/s/${encodeURIComponent(node)}/${encodeURIComponent(info.id)}`;
    } catch (err) { toast(err.message); }
  },
};

document.addEventListener("click", (e) => {
  const nav = e.target.closest("[data-nav]");
  if (nav) {
    e.preventDefault();
    location.hash = nav.dataset.nav;
    return;
  }
  const el = e.target.closest("[data-action]");
  if (!el) return;
  const fn = ACTIONS[el.dataset.action];
  if (!fn) return;
  // Clicks inside a sheet bubble up to the backdrop's closeSheet action. Let them
  // through so controls like the submit button keep their default behavior.
  if (el.classList.contains("sheet-backdrop") && e.target !== el) return;
  e.preventDefault();
  fn(el, e);
});

document.addEventListener("submit", (e) => {
  const form = e.target.closest("form[data-form]");
  if (!form) return;
  const fn = FORMS[form.dataset.form];
  if (fn) fn(form, e);
});

window.addEventListener("hashchange", () => {
  if (S.me) route();
});

// Registered once at startup: pages that become visible again (phone unlock,
// PWA restored from the background) refresh immediately instead of waiting
// for the next poll or reconnect timer.
document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "hidden") onPageHidden();
  else onPageVisible();
});
window.addEventListener("pageshow", (e) => {
  if (e.persisted) onPageVisible();
});

boot();
