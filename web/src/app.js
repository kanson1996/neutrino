import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import { marked } from "marked";
import DOMPurify from "dompurify";
import { messageSignature } from "./message-signature.js";
import { nextReconnectDelay } from "./reconnect.js";
import { getLang, onLangChange, resolveLang, setLang, t } from "./i18n.js";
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
const STATUS_KEYS = new Set(["running", "waiting", "idle", "ended", "failed", "offline", "unknown"]);
const S = {
  me: null, config: null, summary: null, unread: 0,
  cleanup: null, poll: null, pollBusy: false, session: null,
  terminal: null, reportRaw: "", reports: [], pushEnabled: false,
};

const esc = (v) => String(v ?? "").replace(/[&<>"']/g, (c) => ({
  "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
}[c]));
const md = (text) => DOMPurify.sanitize(marked.parse(text || ""));
const statusText = (s) => t("status." + (STATUS_KEYS.has(s) ? s : "unknown"));
const statusClass = (s) => (STATUS_KEYS.has(s) ? s : "unknown");

const locale = () => (getLang() === "zh" ? "zh-CN" : "en-US");
const intlCache = new Map();
const cachedIntl = (key, make) => {
  if (!intlCache.has(key)) intlCache.set(key, make());
  return intlCache.get(key);
};
const dateTimeFormat = (options) => cachedIntl(
  locale() + "|" + JSON.stringify(options),
  () => new Intl.DateTimeFormat(locale(), options),
);
const num = (value, options) => cachedIntl(
  locale() + "|" + JSON.stringify(options || {}),
  () => new Intl.NumberFormat(locale(), options),
).format(value);
const relativeTime = (value, unit) => cachedIntl(
  locale() + "|rtf",
  () => new Intl.RelativeTimeFormat(locale(), { numeric: "auto" }),
).format(value, unit);

const fmtTime = (ms) => {
  if (!ms) return "";
  const d = new Date(ms), now = new Date();
  const sameDay = d.toDateString() === now.toDateString();
  return dateTimeFormat(sameDay
    ? { hour: "2-digit", minute: "2-digit" }
    : { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" }).format(d);
};
const ago = (ms) => {
  if (!ms) return "";
  const diff = Date.now() - ms;
  if (diff < 60000) return t("time.justNow");
  if (diff < 3600000) return relativeTime(-Math.floor(diff / 60000), "minute");
  if (diff < 86400000) return relativeTime(-Math.floor(diff / 3600000), "hour");
  return fmtTime(ms);
};
const bytes = (n) => {
  if (!n) return "";
  const g = n / 1024 / 1024 / 1024;
  if (g >= 1) return num(g, { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + "G";
  return num(n / 1024 / 1024, { maximumFractionDigits: 0 }) + "M";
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
  const init = {
    credentials: "same-origin",
    headers: { Accept: "application/json", "Accept-Language": locale() },
    ...opts,
  };
  if (init.body && typeof init.body !== "string") {
    init.headers = { ...init.headers, "Content-Type": "application/json" };
    init.body = JSON.stringify(init.body);
  }
  const res = await fetch(path, init);
  if (res.status === 401) {
    showLogin(t("login.expiredMessage"));
    throw new Error(t("login.expiredError"));
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText || t("error.requestFailed"));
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
    ${item("home", t("nav.home"), "#/")}
    ${item("sessions", t("nav.sessions"), "#/sessions")}
    ${item("reports", t("nav.reports"), "#/reports")}
    ${item("settings", t("nav.settings"), "#/settings")}
  </nav>`;
}

function shell(active, content) {
  root.innerHTML = `
    <div class="app">
      <header class="topbar">
        <a class="brand" href="#/" data-nav="#/"><span class="brand-mark"></span>neutrino</a>
        <span class="top-spacer"></span>
        <div class="top-actions">
          <a class="icon-btn ${S.unread ? "has-badge" : ""}" href="#/inbox" data-nav="#/inbox" aria-label="${esc(t("nav.inboxAria"))}">
            ${icons.bell}${S.unread ? `<span class="badge">${S.unread > 99 ? "99+" : S.unread}</span>` : ""}
          </a>
          <a class="icon-btn" href="#/settings" data-nav="#/settings" aria-label="${esc(t("nav.settingsAria"))}">${icons.settings}</a>
        </div>
      </header>
      <main>${content}</main>
      ${tabbar(active)}
    </div>`;
}

function renderErrorPage(err) {
  shell("home", `
    <div class="page-head"><div class="grow"><h1>${t("error.title")}</h1></div></div>
    <div class="error-box">${esc(err.message || err)}</div>
    <div style="margin-top:12px"><button class="btn" data-action="reload">${t("common.retry")}</button></div>`);
}

function showLogin(message = "") {
  S.me = null;
  S.cleanup = null;
  root.innerHTML = `
    <div class="login-wrap">
      <div class="login-card fade">
        <div class="login-logo"><span class="brand-mark"></span>neutrino</div>
        <p>${t("login.tagline")}</p>
        <form data-form="login">
          <div class="field">
            <label for="password">${t("login.password")}</label>
            <input id="password" name="password" type="password" autocomplete="current-password" autofocus required>
          </div>
          <button class="btn primary" type="submit">${t("login.submit")}</button>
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
    // Sync the stored server language with this device's choice so
    // notifications and node-side copy follow the latest UI language.
    await api("/api/settings/lang", { method: "PUT", body: { lang: getLang() } }).catch(() => {});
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
  return (S.summary?.nodes || []).find((n) => n.id === id)?.name || id || t("common.node");
}

function nodeSummaryLine(node) {
  const m = node.metrics || {};
  const parts = [];
  if (m.mem_total && m.mem_used) parts.push(t("node.memoryUsage", { used: bytes(m.mem_used), total: bytes(m.mem_total) }));
  if (m.gpu) parts.push(m.gpu);
  if (m.load1) parts.push(t("node.loadLabel") + " " + m.load1);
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
      <div class="recent-title">${esc(s.title || t("common.untitled"))}</div>
      <div class="recent-meta">${statusPill(s.status)}<span class="session-cwd mono">${esc(s.cwd || "")}</span></div>
    </a>`).join("") : `<div class="empty">${t("home.emptyRecent")}</div>`;
  const nodesHtml = nodes.length ? nodes.map((n) => `
    <a class="node-card" data-nav="#/sessions/${encodeURIComponent(n.id)}">
      <span class="dot ${nodeDot(n)}"></span>
      <div class="node-main">
        <div class="node-title">${esc(n.name)} ${n.online ? "" : `<span class="chip">${t("common.offline")}</span>`}</div>
        <div class="node-meta">${esc(nodeSummaryLine(n))}</div>
        <div class="node-counts">
          ${n.counts?.running ? `<span class="chip accent">${esc(t("home.runningChip", { count: num(n.counts.running) }))}</span>` : ""}
          ${n.counts?.waiting ? `<span class="chip warn">${esc(t("home.waitingChip", { count: num(n.counts.waiting) }))}</span>` : ""}
          ${!n.counts?.running && !n.counts?.waiting ? `<span class="chip">${esc(t("home.sessionCount", { count: num(n.sessions?.length || 0) }))}</span>` : ""}
        </div>
      </div>
      <span class="node-chevron">›</span>
    </a>`).join("") : `<div class="empty">${t("home.emptyNodes")}</div>`;
  shell("home", `
    <div class="page-head">
      <div class="grow"><div class="eyebrow">${t("home.eyebrow")}</div><h1>${t("home.title")}</h1><p>${t("home.subtitle")}</p></div>
      <button class="btn primary" data-action="newSession">${t("home.newSession")}</button>
    </div>
    <section class="section"><div class="recent-grid">${recentHtml}</div></section>
    <section class="section">
      <div class="section-head"><h2>${t("home.machines")}</h2><span class="count">${num(nodes.length)}</span><span class="grow"></span>
        <button class="btn small" data-action="enroll">${t("home.enroll")}</button>
      </div>
      <div class="node-list">${nodesHtml}</div>
    </section>`);
}

async function renderSessions(nodeId) {
  let sessions = [];
  let title = t("sessions.all");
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
        <div class="session-title">${esc(s.title || t("common.untitled"))}</div>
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
    </a>`).join("") : `<div class="empty">${nodeId ? t("sessions.emptyNode") : t("sessions.emptyAll")}</div>`;
  shell("sessions", `
    <div class="page-head">
      <div class="grow">
        <a class="backline" href="#/" data-nav="#/">${icons.back} ${t("common.back")}</a>
        <h1>${esc(title)}</h1>
        <p>${nodeId ? t("sessions.subtitleNode") : t("sessions.subtitleAll")}</p>
      </div>
      <button class="btn primary" data-action="newSession" data-node="${esc(nodeId || "")}">${t("home.newSession")}</button>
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
      return `<details class="thinking"><summary>${t("messages.thinking")}</summary><pre>${esc(b.text)}</pre></details>`;
    }
    if (b.type === "tool_use") {
      const sum = toolSummary(b.input);
      return `<details class="tool-card"><summary class="tool-head"><span class="tool-name">${esc(b.name || t("messages.toolFallback"))}</span><span class="tool-args">${esc(sum)}</span></summary><div class="tool-body"><pre>${renderToolInput(b.input)}</pre></div></details>`;
    }
    if (b.type === "tool_result") {
      return `<details class="tool-result ${b.is_error ? "error" : ""}"><summary class="tool-result-label">${b.is_error ? t("messages.toolError") : t("messages.toolOutput")}</summary><pre>${esc(b.content || "")}</pre></details>`;
    }
    return "";
  }).join("");
}

function renderMessagesHTML(messages, info) {
  if (!messages?.length) {
    if (info && !info.live && !info.attachable && info.resumable === false) {
      return `<div class="empty">${t("messages.emptyNoTranscript")}</div>`;
    }
    return `<div class="empty">${t("messages.empty")}</div>`;
  }
  return messages.map((m) => {
    const isToolOnly = (m.blocks || []).every((b) => b.type === "tool_result");
    const role = m.role === "user"
      ? (isToolOnly ? t("messages.toolOutput") : t("messages.roleUser"))
      : t("messages.roleAssistant");
    return `<div class="msg ${m.role} ${m.is_sidechain ? "sidechain" : ""}">
      <div class="msg-role">${esc(role)}${m.is_sidechain ? `<span>${t("messages.sidechain")}</span>` : ""}<span>${fmtTime(m.timestamp)}</span></div>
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
    : (live ? `<div class="approval-options"><button class="btn small" data-action="terminal">${t("session.approval.openTerminal")}</button></div>`
      : `<div class="approval-body">${t("session.approval.externalOnly")}</div>`);
  return `<div class="approval" id="approval">
    <div class="approval-title">${t("session.approval.title")}</div>
    <div class="approval-body">${t("session.approval.body")}</div>
    ${action}
    <details style="margin-top:10px"><summary class="small muted">${t("session.approval.viewScreen")}</summary><div class="approval-pane">${esc(pane?.text || t("session.approval.screenFailed"))}</div></details>
  </div>`;
}

function sessionHeaderHTML(info) {
  const live = info.live || info.attachable;
  // A session with no transcript cannot be resumed: Claude has nothing to load.
  const canResume = !live && info.resumable !== false && !["running", "waiting", "offline"].includes(info.status);
  const noTranscript = info.resumable === false;
  return `<div class="session-header" id="session-header">
    <div class="session-header-main">
      <h1>${esc(info.title || t("session.fallbackTitle"))}</h1>
      <div class="session-sub">
        <span id="session-status" class="status ${statusClass(info.status)}">${statusText(info.status)}</span>
        ${info.cwd ? `<span class="cwd">${esc(info.cwd)}</span>` : ""}
        ${info.model ? `<span class="chip">${esc(info.model)}</span>` : ""}
      </div>
    </div>
    <div class="session-actions">
      ${live ? `<button class="btn small" data-action="terminal">${icons.terminal} ${t("session.terminal")}</button>` : (canResume ? `<button class="btn small" data-action="resume">${t("session.resume")}</button>` : `<span class="chip">${noTranscript ? t("session.noTranscript") : t("session.readOnly")}</span>`)}
      ${live ? `<button class="btn small danger" data-action="stop">${t("session.stop")}</button>` : ""}
    </div>
  </div>`;
}

function composerPlaceholder(info) {
  const live = info.live || info.attachable;
  if (live) return info.status === "waiting" ? t("session.composer.waitingPlaceholder") : t("session.composer.placeholder");
  return info.resumable === false ? t("session.composer.noTranscriptPlaceholder") : t("session.composer.endedPlaceholder");
}

function composerHTML(info) {
  const live = info.live || info.attachable;
  const waiting = info.status === "waiting";
  const disabled = !live || waiting;
  const placeholder = composerPlaceholder(info);
  return `<div class="composer-wrap">
    <form class="composer" data-form="composer">
      <textarea id="composer-input" rows="1" placeholder="${esc(placeholder)}" ${disabled ? "disabled" : ""}></textarea>
      <button class="send-btn" type="submit" ${disabled ? "disabled" : ""}>↑</button>
    </form>
    <div class="composer-note ${waiting ? "" : "offline"}" id="composer-note">${waiting ? t("session.composer.waitingNote") : (live ? t("session.composer.hint") : t("session.composer.notRunning"))}</div>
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
    messagesError = e.message || t("error.readFailed");
    messages = [];
  }
  let pane = null;
  if (info.status === "waiting") {
    pane = await api(`/api/sessions/${encodeURIComponent(nodeId)}/${encodeURIComponent(id)}/pane`).catch(() => null);
  }
  S.session = { nodeId, id, info, messages, pane, messagesError, signature: messageSignature(messages), tick: 0 };
  renderSessionView();
}

function terminalPanelHTML() {
  return `<div class="terminal-panel hidden" id="terminal-panel">
        <div class="terminal-head"><span class="tool-name">${t("session.terminalPanelTitle")}</span><span class="grow"></span>
          <button class="btn small ghost" data-action="terminal">${t("session.terminalCollapse")}</button></div>
        <div class="terminal-host" id="terminal-host"></div>
        <div class="terminal-hint">${t("session.terminalHint")}</div>
      </div>`;
}

function renderSessionView({ includeTerminalPanel = true, scrollToLatest = true } = {}) {
  if (!S.session) return;
  const { info, messages, pane, messagesError } = S.session;
  shell("sessions", `
    <div class="session-page">
      <div class="backline" data-nav="#/sessions/${encodeURIComponent(info.node_id)}">${icons.back} ${esc(info.node_name || info.node_id)}</div>
      ${sessionHeaderHTML(info)}
      ${includeTerminalPanel ? terminalPanelHTML() : ""}
      ${messagesError ? `<div class="error-box" style="margin-top:12px">${esc(t("session.messagesError", { error: messagesError }))}</div>` : ""}
      <div class="messages" id="messages">${renderMessagesHTML(messages, info)}</div>
      <div id="approval-slot">${approvalHTML(pane, info.status, info)}</div>
      ${composerHTML(info)}
    </div>`);
  if (scrollToLatest) {
    requestAnimationFrame(() => window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "auto" }));
  }
  attachComposer();
  startPolling();
}

// Language changes re-render the current view in place. On a session page with
// a live xterm, the terminal panel (and its socket) is detached and re-attached
// around the shell re-render, so switching language never reconnects it.
function rerenderForLang() {
  if (!S.me) { showLogin(); return; }
  if (S.terminal && S.session) { rerenderSessionPreservingTerminal(); return; }
  route().catch(() => {});
}

function rerenderSessionPreservingTerminal() {
  const panel = document.getElementById("terminal-panel");
  const scrollY = window.scrollY;
  if (panel) panel.remove();
  renderSessionView({ includeTerminalPanel: false, scrollToLatest: false });
  if (!panel) {
    window.scrollTo({ top: scrollY, behavior: "auto" });
    return;
  }
  const header = document.getElementById("session-header");
  if (header) header.insertAdjacentElement("afterend", panel);
  window.scrollTo({ top: scrollY, behavior: "auto" });
  const title = panel.querySelector(".terminal-head .tool-name");
  if (title) title.textContent = t("session.terminalPanelTitle");
  const collapse = panel.querySelector('[data-action="terminal"]');
  if (collapse) collapse.textContent = t("session.terminalCollapse");
  const hint = panel.querySelector(".terminal-hint");
  if (hint) hint.textContent = t("session.terminalHint");
  if (!panel.classList.contains("hidden")) {
    setTimeout(() => {
      const term = S.terminal;
      if (term) { try { term.resize(); } catch (_) {} }
    }, 80);
  }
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
        const nearBottom = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 120;
        box.innerHTML = renderMessagesHTML(messages, current.info);
        if (nearBottom) window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "auto" });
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
          if (slot) {
            const nearBottom = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 120;
            slot.innerHTML = approvalHTML(pane, current.info.status, current.info);
            if (nearBottom) window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "auto" });
          }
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
    input.placeholder = composerPlaceholder(S.session.info);
  }
  if (send) send.disabled = !live || waiting;
  if (note) {
    note.className = "composer-note " + (waiting ? "" : "offline");
    note.textContent = waiting
      ? t("session.composer.waitingNote")
      : (live ? t("session.composer.hint") : t("session.composer.notRunning"));
  }
}

async function sendMessage(text) {
  if (!S.session) return;
  text = text.trim();
  if (!text) return;
  if (S.session.info.status === "waiting") { toast(t("session.toastWaiting")); return; }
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
  if (!info.live && !info.attachable) { toast(t("session.composer.notRunning")); return; }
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
  if (!nodes.length) { toast(t("newSession.noNodes")); return; }
  const cwds = [...new Set(allSessions().map((s) => s.cwd).filter(Boolean))].slice(0, 30);
  const options = nodes.map((n) => `<option value="${esc(n.id)}" ${n.id === nodeId ? "selected" : ""}>${esc(n.name)}${n.online ? "" : esc(t("common.offlineSuffix"))}</option>`).join("");
  openSheet(`
    <div class="sheet-head"><h2>${t("newSession.title")}</h2><span class="grow"></span><button class="btn small ghost" data-action="closeSheet">${t("common.close")}</button></div>
    <form data-form="newSession">
      <div class="field"><label>${t("newSession.node")}</label><select name="node" required>${options}</select></div>
      <div class="field"><label>${t("newSession.cwd")}</label>
        <input name="cwd" list="cwd-list" placeholder="${esc(t("newSession.cwdPlaceholder"))}" required>
        <datalist id="cwd-list">${cwds.map((c) => `<option value="${esc(c)}">`).join("")}</datalist>
        <div class="hint">${t("newSession.cwdHint")}</div>
      </div>
      <div class="field"><label>${t("newSession.prompt")}</label><textarea name="prompt" placeholder="${esc(t("newSession.promptPlaceholder"))}"></textarea></div>
      <div class="form-row">
        <div class="field"><label>${t("newSession.model")}</label><select name="model"><option value="">${t("newSession.modelDefault")}</option><option value="sonnet">sonnet</option><option value="opus">opus</option><option value="haiku">haiku</option></select></div>
        <div class="field"><label>${t("newSession.permission")}</label><select name="permission_mode"><option value="">${t("newSession.permissionDefault")}</option><option value="acceptEdits">${t("newSession.permissionAcceptEdits")}</option><option value="plan">${t("newSession.permissionPlan")}</option><option value="manual">${t("newSession.permissionManual")}</option><option value="dontAsk">${t("newSession.permissionDontAsk")}</option><option value="auto">${t("newSession.permissionAuto")}</option><option value="bypassPermissions">${t("newSession.permissionBypass")}</option></select></div>
      </div>
      <div class="sheet-actions"><button class="btn ghost" type="button" data-action="closeSheet">${t("common.cancel")}</button><button class="btn primary" type="submit">${t("newSession.start")}</button></div>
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
      <div class="sheet-head"><h2>${t("enroll.title")}</h2><span class="grow"></span><button class="btn small ghost" data-action="closeSheet">${t("common.close")}</button></div>
      <p class="small muted">${t("enroll.body")}</p>
      <div class="enroll-box"><div class="enroll-code">${esc(data.code)}</div>
        <div class="enroll-cmd" id="enroll-cmd">${esc(data.install_command)}</div>
        <div class="copy-line"><button class="btn small" data-action="copy" data-copy-target="enroll-cmd">${t("enroll.copyCommand")}</button></div>
      </div>
      <div class="hint muted small" style="margin-top:10px">${t("enroll.hint")}</div>`);
  } catch (e) { toast(e.message); }
}

async function copyTarget(id) {
  const el = document.getElementById(id);
  if (!el) return;
  try {
    await navigator.clipboard.writeText(el.textContent.trim());
    toast(t("common.copied"));
  } catch (_) { toast(t("common.copyFailed")); }
}

function reportMetaLine(rep) {
  if (!rep) return "";
  if (rep.generated_by) {
    return esc(t("reports.metaGenerated", {
      author: rep.generated_by,
      model: rep.model ? ` · ${rep.model}` : "",
    }));
  }
  return rep.markdown ? esc(t("reports.metaDraft")) : "";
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
    if (job.status === "error") throw new Error(job.error || t("reports.generateFailedToast"));
    if (Date.now() - started > 5 * 60 * 1000) throw new Error(t("reports.timeout"));
    if (box) {
      const secs = Math.round((Date.now() - started) / 1000);
      box.innerHTML = `<div class="loading">${esc(t("reports.generating", { seconds: num(secs) }))}</div>`;
    }
  }
}

async function renderReports() {
  let reports = [];
  let settings = { template: "", prompt: "", node_id: "", model: "" };
  await Promise.all([
    api("/api/reports").then((d) => { reports = d.reports || []; }).catch(() => {}),
    api(`/api/reports/settings?lang=${getLang()}`).then((d) => { settings = { ...settings, ...d }; }).catch(() => {}),
  ]);
  if (!S.summary) await loadSummary().catch(() => {});
  S.reports = reports;
  const today = new Date().toLocaleDateString("sv-SE");
  const selected = reports.find((r) => r.date === S.reportDate) || reports[0] || null;
  S.reportRaw = selected?.markdown || "";
  S.reportDate = selected?.date || "";
  const nodes = S.summary?.nodes || [];
  const nodeOptions = [
    `<option value="">${t("reports.machineNone")}</option>`,
    ...nodes.map((n) => `<option value="${esc(n.id)}" ${n.id === settings.node_id ? "selected" : ""}>${esc(n.name)}${n.online ? "" : esc(t("common.offlineSuffix"))}</option>`),
  ].join("");
  const options = reports.map((r) => `<option value="${esc(r.date)}" ${r.date === selected?.date ? "selected" : ""}>${esc(r.date)}</option>`).join("");
  shell("reports", `
    <div class="page-head"><div class="grow"><div class="eyebrow">${t("reports.eyebrow")}</div><h1>${t("reports.title")}</h1><p>${t("reports.subtitle")}</p></div></div>
    <details class="report-config" open>
      <summary>${t("reports.configSummary")}</summary>
      <div class="form-row">
        <div class="field"><label>${t("reports.machineLabel")}</label>
          <select id="report-node">${nodeOptions}</select>
          <div class="hint">${t("reports.machineHint")}</div>
        </div>
        <div class="field"><label>${t("newSession.model")}</label>
          <select id="report-model">
            <option value="" ${settings.model ? "" : "selected"}>${t("newSession.modelDefault")}</option>
            <option value="sonnet" ${settings.model === "sonnet" ? "selected" : ""}>sonnet</option>
            <option value="opus" ${settings.model === "opus" ? "selected" : ""}>opus</option>
            <option value="haiku" ${settings.model === "haiku" ? "selected" : ""}>haiku</option>
          </select>
        </div>
      </div>
      <div class="field"><label>${t("reports.templateLabel")}</label>
        <textarea class="report-editor" id="report-template" placeholder="${esc(t("reports.templatePlaceholder"))}">${esc(settings.template || "")}</textarea>
      </div>
      <div class="field"><label>${t("reports.promptLabel")}</label>
        <textarea id="report-prompt" placeholder="${esc(t("reports.promptPlaceholder"))}">${esc(settings.prompt || "")}</textarea>
      </div>
      <div class="copy-line"><button class="btn small ghost" data-action="reportSaveSettings">${t("reports.saveSettings")}</button></div>
    </details>
    <div class="report-toolbar">
      <input id="report-date" type="date" value="${esc(today)}">
      <button class="btn primary" data-action="reportGenerate">${t("reports.generate")}</button>
      <select id="report-select" ${reports.length ? "" : "disabled"}><option value="">${reports.length ? "" : t("reports.noHistory")}</option>${options}</select>
      <span class="grow"></span>
      <button class="btn small" data-action="reportEdit">${t("common.edit")}</button>
      <button class="btn small" data-action="reportDownload">${t("common.downloadMd")}</button>
      <button class="btn small" data-action="reportCopy">${t("common.copy")}</button>
    </div>
    <div class="report-meta small muted" id="report-meta">${reportMetaLine(selected)}</div>
    <div class="report" id="report-body">${selected ? md(selected.markdown) : `<div class="empty">${t("reports.empty")}</div>`}</div>`);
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
  if (!S.reportDate) { toast(t("reports.needFirst")); return; }
  const body = document.getElementById("report-body");
  if (!body) return;
  body.innerHTML = `<textarea class="report-editor" id="report-editor">${esc(S.reportRaw)}</textarea>
    <div class="sheet-actions"><button class="btn ghost" data-action="reportCancel">${t("common.cancel")}</button><button class="btn primary" data-action="reportSave">${t("common.save")}</button></div>`;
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
        <div class="inbox-meta"><span>${esc(n.node_name || n.node_id || "")}</span><span>${ago(n.created_at)}</span>${n.read ? "" : `<span class="chip accent">${t("inbox.unread")}</span>`}</div>
      </div>
    </div>`).join("") : `<div class="empty">${t("inbox.empty")}</div>`;
  shell("home", `
    <div class="page-head"><div class="grow"><div class="eyebrow">${t("inbox.eyebrow")}</div><h1>${t("inbox.title")}</h1><p>${t("inbox.subtitle")}</p></div></div>
    <div class="inbox-list">${rows}</div>`);
}

function versionText(v) {
  return String(v || "dev").replace(/^v/, "");
}

function versionLabel(v) {
  return esc(versionText(v));
}

async function loadVersionPanel(force = false) {
  const hubBox = document.getElementById("hub-version");
  const nodeBox = document.getElementById("node-versions");
  if (!hubBox) return;
  hubBox.innerHTML = `<div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">${t("update.checking")}</div></div>`;
  let data;
  try {
    data = await api("/api/update" + (force ? "?refresh=1" : ""));
  } catch (e) {
    hubBox.innerHTML = `<div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">${esc(t("update.checkFailed", { error: e.message }))}</div></div>`;
    return;
  }
  const hub = data.hub || {};
  const latest = hub.latest || "";
  const chip = hub.available
    ? `<span class="chip accent">${esc(t("update.available", { version: versionText(latest) }))}</span>`
    : (hub.dev ? `<span class="chip">${t("update.devBuild")}</span>` : (latest ? `<span class="chip">${t("update.latest")}</span>` : ""));
  const detail = [
    hub.commit ? esc(t("update.commit", { commit: hub.commit })) : "",
    latest ? esc(t("update.latestVersion", { version: versionText(latest) })) : t("update.noRelease"),
    hub.checked_at ? esc(t("update.checkedAt", { time: ago(Date.parse(hub.checked_at)) })) : "",
    data.repo ? esc(t("update.releases", { repo: data.repo })) : "",
  ].filter(Boolean).join(" · ");
  const errLine = data.error ? `<div class="settings-item-desc">${esc(t("update.checkFailed", { error: data.error }))}</div>` : "";
  hubBox.innerHTML = `<div class="settings-item-main">
      <div class="settings-item-title">hub ${versionLabel(hub.current)} ${chip}</div>
      <div class="settings-item-desc">${detail}</div>
      ${errLine}
    </div>
    <div class="copy-line">
      <button class="btn small" data-action="checkUpdate">${t("update.checkButton")}</button>
      ${hub.available ? `<button class="btn small primary" data-action="upgradeHub">${t("update.upgradeRestart")}</button>` : ""}
    </div>`;
  if (!nodeBox) return;
  const nodes = data.nodes || [];
  const rows = nodes.map((n) => {
    const tags = [
      n.online ? "" : `<span class="chip">${t("common.offline")}</span>`,
      n.auto_update ? `<span class="chip accent">${t("update.autoUpdate")}</span>` : "",
      n.update_available ? `<span class="chip warn">${esc(t("update.available", { version: versionText(latest) }))}</span>` : "",
      !n.binary_available && n.update_available ? `<span class="chip danger">${t("update.noBinary")}</span>` : "",
    ].filter(Boolean).join(" ");
    const canUpgrade = n.update_available && n.online && n.binary_available;
    return `<div class="settings-item">
        <div class="settings-item-main">
          <div class="settings-item-title">${esc(n.name)} ${versionLabel(n.version)} ${tags}</div>
          <div class="settings-item-desc">${esc(n.os || "")}/${esc(n.arch || "")}${n.last_seen ? ` · ${esc(t("update.lastSeen", { time: ago(n.last_seen) }))}` : ""}</div>
        </div>
        ${canUpgrade ? `<button class="btn small primary" data-action="upgradeNode" data-node="${esc(n.id)}" data-name="${esc(n.name)}">${t("update.upgrade")}</button>` : ""}
      </div>`;
  }).join("");
  nodeBox.innerHTML = nodes.length ? rows : `<div class="settings-item"><div class="settings-item-main"><div class="settings-item-desc">${t("update.noNodes")}</div></div></div>`;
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
  const lang = getLang();
  shell("settings", `
    <div class="page-head"><div class="grow"><div class="eyebrow">${t("settings.eyebrow")}</div><h1>${t("settings.title")}</h1><p>${t("settings.subtitle")}</p></div></div>
    <div class="settings-group">
      <h2>${t("home.machines")}</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">${esc(t("settings.machinesCount", { total: num(nodes.length), online: num(online) }))}</div><div class="settings-item-desc">${esc(S.config?.public_url || location.origin)}</div></div><button class="btn small primary" data-action="enroll">${t("home.enroll")}</button></div>
      ${nodes.map((n) => `<div class="settings-item"><span class="dot ${nodeDot(n)}"></span><div class="settings-item-main"><div class="settings-item-title">${esc(n.name)}</div><div class="settings-item-desc">${esc(nodeSummaryLine(n))}</div></div><span class="small muted">${n.online ? t("common.online") : t("common.offline")}</span></div>`).join("")}
    </div>
    <div class="settings-group">
      <h2>${t("settings.notifications")}</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">${t("settings.pushTitle")}</div><div class="settings-item-desc">${S.pushEnabled ? t("settings.pushEnabledDesc") : t("settings.pushDisabledDesc")}</div></div><button class="btn small" data-action="enablePush">${S.pushEnabled ? t("settings.pushEnabled") : t("settings.pushEnable")}</button></div>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">${t("settings.pushChannelTitle")}</div><div class="settings-item-desc">${t("settings.pushChannelDesc")}</div></div></div>
    </div>
    <div class="settings-group">
      <h2>${t("settings.languageTitle")}</h2>
      <div class="settings-item">
        <div class="settings-item-main"><div class="settings-item-desc">${t("settings.languageDesc")}</div></div>
        <select data-lang-select aria-label="${esc(t("settings.languageTitle"))}">
          <option value="en" ${lang === "en" ? "selected" : ""}>${t("settings.languageEn")}</option>
          <option value="zh" ${lang === "zh" ? "selected" : ""}>${t("settings.languageZh")}</option>
        </select>
      </div>
    </div>
    <div class="settings-group">
      <h2>${t("settings.versionTitle")}</h2>
      <div class="settings-item" id="hub-version"><div class="settings-item-main"><div class="settings-item-title">hub</div><div class="settings-item-desc">${t("update.checking")}</div></div></div>
      <div id="node-versions"></div>
    </div>
    <div class="settings-group">
      <h2>${t("settings.about")}</h2>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">neutrino ${esc(S.config?.version || "")}</div><div class="settings-item-desc">${t("settings.aboutDesc")}</div></div></div>
      <div class="settings-item"><div class="settings-item-main"><div class="settings-item-title">${t("settings.deviceTitle")}</div><div class="settings-item-desc">${t("settings.deviceDesc")}</div></div><button class="btn small danger" data-action="logout">${t("settings.logout")}</button></div>
    </div>`);
  loadVersionPanel();
}

async function enablePush() {
  try {
    if (!("serviceWorker" in navigator) || !("PushManager" in window)) {
      throw new Error(t("push.unsupported"));
    }
    const key = await api("/api/push/key");
    if (!key.public_key) throw new Error(t("push.noVapid"));
    const reg = await navigator.serviceWorker.ready;
    const permission = await Notification.requestPermission();
    if (permission !== "granted") throw new Error(t("push.denied"));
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
    toast(t("push.enabled"));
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
    showLogin(t("login.loggedOut"));
  },
  enroll: () => enroll(),
  copy: (el) => copyTarget(el.dataset.copyTarget),
  newSession: (el) => openNewSession(el.dataset.node || ""),
  terminal: () => toggleTerminal(),
  resume: async () => {
    if (!S.session) return;
    try {
      await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/resume`, { method: "POST", body: {} });
      toast(t("session.resumed"));
      await loadSummary();
      route();
    } catch (e) { toast(e.message); }
  },
  stop: async () => {
    if (!S.session || !confirm(t("session.stopConfirm"))) return;
    try {
      await api(`/api/sessions/${encodeURIComponent(S.session.nodeId)}/${encodeURIComponent(S.session.id)}/stop`, { method: "POST", body: {} });
      toast(t("session.stopped"));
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
    if (box) box.innerHTML = `<div class="loading">${t("reports.extracting")}</div>`;
    try {
      let rep = await api("/api/reports/generate", {
        method: "POST",
        body: { date, node: values.node_id, template: values.template, prompt: values.prompt, model: values.model, lang: getLang() },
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
      toast(rep.generated_by ? t("reports.generatedBy", { author: rep.generated_by }) : t("reports.generatedDraft"));
    } catch (e) {
      if (box) box.innerHTML = `<div class="error-box">${esc(t("reports.generateFailed", { error: e.message }))}</div>` + previous;
      toast(t("reports.generateFailedToast"));
    } finally {
      if (el) el.disabled = false;
    }
  },
  checkUpdate: () => loadVersionPanel(true),
  upgradeHub: async () => {
    if (!confirm(t("update.hubRestartConfirm"))) return;
    try {
      const res = await api("/api/update/apply", { method: "POST", body: {} });
      toast(t("update.upgradingTo", { version: res.version }));
      const ok = await waitHubRestart(res.previous);
      if (ok) { toast(t("update.hubUpgraded")); location.reload(); }
      else toast(t("update.hubRestartTimeout"));
    } catch (e) { toast(e.message); }
  },
  upgradeNode: async (el) => {
    const id = el.dataset.node;
    const name = el.dataset.name || t("update.nodeFallback");
    if (!confirm(t("update.nodeConfirm", { name }))) return;
    el.disabled = true;
    try {
      const res = await api(`/api/nodes/${encodeURIComponent(id)}/update`, { method: "POST", body: {} });
      toast(t("update.nodeUpgrading", { node: res.node, version: res.version }));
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
      toast(t("reports.settingsSaved"));
    } catch (e) { toast(e.message); }
  },
  reportCopy: async () => {
    if (!S.reportRaw) { toast(t("reports.needFirst")); return; }
    try { await navigator.clipboard.writeText(S.reportRaw); toast(t("common.copyMarkdown")); }
    catch (_) { toast(t("common.copyFailedShort")); }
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
      toast(t("common.saved"));
      await renderReports();
    } catch (e) { toast(e.message); }
  },
  reportDownload: () => {
    if (!S.reportRaw) { toast(t("reports.needFirst")); return; }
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
        method: "POST",
        headers: { "Content-Type": "application/json", "Accept-Language": locale() },
        body: JSON.stringify({ password: form.password.value }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || t("login.failed"));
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
    if (permission === "bypassPermissions" && !confirm(t("newSession.bypassConfirm"))) return;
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

document.addEventListener("change", (e) => {
  const select = e.target.closest("[data-lang-select]");
  if (!select) return;
  setLang(select.value);
  // Best effort: keep the hub's stored language in sync for notifications.
  api("/api/settings/lang", { method: "PUT", body: { lang: select.value } }).catch(() => {});
  // An explicit choice wins over a ?lang= link on the next reload too.
  try {
    const url = new URL(location.href);
    if (url.searchParams.has("lang")) {
      url.searchParams.delete("lang");
      history.replaceState(null, "", url.pathname + url.search + url.hash);
    }
  } catch (_) {}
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

// Resolve the language once before the first render. A ?lang= override and the
// settings switcher both persist through setLang, so shared links stick.
setLang(resolveLang());
onLangChange(() => rerenderForLang());

boot();
