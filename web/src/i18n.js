// Minimal i18n for the web UI: flat keys, {name} interpolation, no framework.
// The dictionary is plain data; callers that inject strings into HTML still
// need to escape values that come from the server or the user.

export const LANG_KEY = "neutrino.lang";

export const messages = {
  en: {
    "app.title": "neutrino · Claude Code Remote",

    "common.retry": "Retry",
    "common.cancel": "Cancel",
    "common.close": "Close",
    "common.save": "Save",
    "common.saved": "Saved",
    "common.copied": "Copied",
    "common.copy": "Copy",
    "common.copyFailed": "Copy failed, please select manually",
    "common.copyMarkdown": "Copied Markdown",
    "common.copyFailedShort": "Copy failed",
    "common.node": "node",
    "common.offline": "Offline",
    "common.online": "Online",
    "common.offlineSuffix": " (offline)",
    "common.untitled": "Untitled session",
    "common.back": "Back",
    "common.edit": "Edit",
    "common.downloadMd": "Download .md",

    "nav.home": "Machines",
    "nav.sessions": "Sessions",
    "nav.reports": "Reports",
    "nav.settings": "Me",
    "nav.inboxAria": "Notifications",
    "nav.settingsAria": "Settings",

    "status.running": "Running",
    "status.waiting": "Waiting for you",
    "status.idle": "Idle",
    "status.ended": "Ended",
    "status.failed": "Failed",
    "status.offline": "Offline",
    "status.unknown": "Unknown",

    "time.justNow": "just now",

    "login.tagline": "The remote control for Claude Code. Sign in to your self-hosted hub.",
    "login.password": "Admin password",
    "login.submit": "Sign in",
    "login.expiredMessage": "Your session expired. Please sign in again.",
    "login.expiredError": "Session expired",
    "login.failed": "Sign-in failed",
    "login.loggedOut": "Signed out",

    "error.title": "Something went wrong",
    "error.requestFailed": "Request failed",
    "error.readFailed": "Failed to read",

    "home.eyebrow": "Command deck",
    "home.title": "Continue",
    "home.subtitle": "All your Claude sessions across machines, in one place.",
    "home.newSession": "+ New",
    "home.machines": "Machines",
    "home.enroll": "Connect machine",
    "home.emptyRecent": "No sessions yet. Connect a machine, then start your first session.",
    "home.emptyNodes": "No machines yet. Connect your first machine.",
    "home.runningChip": "{count} running",
    "home.waitingChip": "{count} waiting",
    "home.sessionCount": "{count} sessions",

    "node.memoryUsage": "Memory {used}/{total}",
    "node.loadLabel": "load",

    "sessions.all": "All sessions",
    "sessions.emptyNode": "No sessions on this machine yet.",
    "sessions.emptyAll": "No sessions yet.",
    "sessions.subtitleNode": "Native Claude sessions on this machine",
    "sessions.subtitleAll": "Native Claude sessions across all machines",

    "session.fallbackTitle": "Session",
    "session.terminal": "Terminal",
    "session.resume": "Resume",
    "session.noTranscript": "No transcript",
    "session.readOnly": "Read-only",
    "session.stop": "Stop",
    "session.terminalPanelTitle": "terminal",
    "session.terminalCollapse": "Collapse",
    "session.terminalHint": "Full tmux terminal; Esc / arrow keys / number keys all work.",
    "session.messagesError": "Failed to load messages: {error} (the node may be offline; refresh later or SSH in directly)",
    "session.composer.waitingPlaceholder": "Waiting for confirmation — handle the options above first",
    "session.composer.placeholder": "Type a message…",
    "session.composer.noTranscriptPlaceholder": "This session has no transcript and cannot be resumed",
    "session.composer.endedPlaceholder": "Session ended — tap Resume to continue",
    "session.composer.waitingNote": "Waiting for you: use the buttons above or open the terminal; Claude will not choose automatically.",
    "session.composer.hint": "Enter to send · Shift+Enter for a new line",
    "session.composer.notRunning": "Session is not running",
    "session.toastWaiting": "Handle the confirmation options first",
    "session.resumed": "Resumed",
    "session.stopped": "Stopped",
    "session.stopConfirm": "Stop this session? The transcript is kept and you can resume later.",
    "session.approval.title": "⚠ Needs your confirmation",
    "session.approval.body": "Claude is waiting in the terminal for your choice. Your selection is sent as a keypress to the original terminal.",
    "session.approval.openTerminal": "Open the raw terminal",
    "session.approval.externalOnly": "This session was not started in neutrino's tmux, so it is read-only. Please handle it in the original terminal.",
    "session.approval.viewScreen": "View terminal screen",
    "session.approval.screenFailed": "Failed to read the screen; open the terminal.",

    "messages.thinking": "Thinking",
    "messages.toolFallback": "tool",
    "messages.toolError": "Tool error",
    "messages.toolOutput": "Tool output",
    "messages.roleUser": "You",
    "messages.roleAssistant": "Claude",
    "messages.sidechain": "· subagent",
    "messages.emptyNoTranscript": "No transcript was found for this session. It may have exited at startup and can no longer be resumed.",
    "messages.empty": "No messages yet. The session may have just started, or it is still waiting for Claude's first reply.",

    "newSession.title": "New session",
    "newSession.node": "Machine",
    "newSession.cwd": "Project directory",
    "newSession.cwdPlaceholder": "/home/you/project",
    "newSession.cwdHint": "Must be a directory allowed on that machine. Paths under the user's home are allowed by default.",
    "newSession.prompt": "First prompt (optional)",
    "newSession.promptPlaceholder": "Hand today's work to Claude…",
    "newSession.model": "Model",
    "newSession.modelDefault": "Use machine default",
    "newSession.permission": "Permissions",
    "newSession.permissionDefault": "Default",
    "newSession.permissionAcceptEdits": "Auto-accept edits",
    "newSession.permissionPlan": "Plan mode",
    "newSession.permissionManual": "Manual confirmation",
    "newSession.permissionDontAsk": "Don't ask",
    "newSession.permissionAuto": "Auto",
    "newSession.permissionBypass": "Bypass permissions (dangerous)",
    "newSession.start": "Start",
    "newSession.noNodes": "Connect a machine first",
    "newSession.bypassConfirm": "Bypassing permissions lets Claude run any command. Are you sure?",

    "enroll.title": "Connect machine",
    "enroll.body": "Run this command on the target machine. The code is valid for 10 minutes and can be used once.",
    "enroll.copyCommand": "Copy command",
    "enroll.hint": "After installation the node runs as your Unix user, using that user's Claude sessions and tmux. It never runs as root.",

    "reports.eyebrow": "Cross-machine",
    "reports.title": "Reports",
    "reports.subtitle": "Extract facts on the machines first, then let Claude Code on any machine draft the report from your template.",
    "reports.configSummary": "Generation settings · template / message / machine",
    "reports.machineLabel": "Which machine's Claude Code to use",
    "reports.machineNone": "Don't call Claude (facts-only draft)",
    "reports.machineHint": "Runs in tool-less mode and does not write to session history. Leave unset to generate only a facts draft.",
    "reports.templateLabel": "Report template (Markdown, {{date}} supported)",
    "reports.templatePlaceholder": "# Daily report · {{date}}",
    "reports.promptLabel": "Extra message / requirements (optional)",
    "reports.promptPlaceholder": "e.g. group by project, highlight risks and tomorrow's plan, keep it concise; do not mention \"today\".",
    "reports.saveSettings": "Save settings",
    "reports.generate": "Generate",
    "reports.noHistory": "No reports yet",
    "reports.empty": "No reports yet. Pick a machine, adjust the template, then hit Generate.",
    "reports.metaGenerated": "Generated by Claude on {author}{model}",
    "reports.metaDraft": "Facts draft (no model call)",
    "reports.generating": "Claude is drafting from the template… {seconds}s elapsed; usually 30–90s.",
    "reports.extracting": "Extracting facts from each machine and letting Claude draft from your template… usually 30–90s.",
    "reports.generateFailed": "Generation failed: {error}",
    "reports.generateFailedToast": "Generation failed",
    "reports.timeout": "Generation timed out; please try again later",
    "reports.needFirst": "Generate a report first",
    "reports.settingsSaved": "Settings saved",
    "reports.generatedBy": "Generated by Claude on {author}",
    "reports.generatedDraft": "Facts draft generated",

    "inbox.eyebrow": "Inbox",
    "inbox.title": "Notifications",
    "inbox.subtitle": "Pending confirmations and completion notices from all machines.",
    "inbox.empty": "No notifications yet. They appear here when Claude needs you or a task finishes.",
    "inbox.unread": "Unread",

    "settings.eyebrow": "Self-hosted",
    "settings.title": "Me",
    "settings.subtitle": "Single user · self-hosted · sessions never leave your machines.",
    "settings.machinesCount": "{total} machines, {online} online",
    "settings.notifications": "Notifications",
    "settings.pushTitle": "Push notifications",
    "settings.pushEnabledDesc": "Browser push is enabled",
    "settings.pushDisabledDesc": "When enabled, confirmations and task completions are pushed to this device.",
    "settings.pushEnabled": "Enabled",
    "settings.pushEnable": "Enable",
    "settings.pushChannelTitle": "Notification channel",
    "settings.pushChannelDesc": "Web Push (on iOS, add to Home Screen first) · an optional Bark webhook is configured in the hub config.",
    "settings.versionTitle": "Versions and updates",
    "settings.about": "About",
    "settings.aboutDesc": "One neu binary: hub + node + CLI. Your data stays on your machines.",
    "settings.deviceTitle": "Signed-in device",
    "settings.deviceDesc": "This browser is signed in as admin. After signing out you need the password again.",
    "settings.logout": "Sign out",
    "settings.languageTitle": "Language",
    "settings.languageDesc": "Changes take effect immediately and are remembered on this device.",
    "settings.languageEn": "English",
    "settings.languageZh": "Chinese",

    "update.checking": "Checking for updates…",
    "update.checkFailed": "Failed to check for updates: {error}",
    "update.available": "Update available: {version}",
    "update.devBuild": "Development build",
    "update.latest": "Up to date",
    "update.noRelease": "No release version found",
    "update.commit": "commit {commit}",
    "update.latestVersion": "latest {version}",
    "update.checkedAt": "checked {time}",
    "update.releases": "releases: {repo}",
    "update.checkButton": "Check for updates",
    "update.upgradeRestart": "Upgrade and restart",
    "update.autoUpdate": "Auto-update",
    "update.noBinary": "Hub has no binary for this platform",
    "update.lastSeen": "last seen {time}",
    "update.upgrade": "Upgrade",
    "update.noNodes": "No machines connected yet.",
    "update.hubRestartConfirm": "Upgrade the hub and restart automatically? Running jobs will be interrupted and the page will reconnect.",
    "update.upgradingTo": "Upgrading to {version} and restarting…",
    "update.hubUpgraded": "Hub upgraded. Reloading…",
    "update.hubRestartTimeout": "The hub did not restart within 30 seconds; please check the service manually",
    "update.nodeFallback": "node",
    "update.nodeConfirm": "Upgrade neu on {name} to the latest version? The node restarts automatically; tmux sessions are unaffected.",
    "update.nodeUpgrading": "{node} is upgrading to {version}…",

    "push.unsupported": "This browser does not support Web Push (on iOS, add to Home Screen first)",
    "push.noVapid": "The hub has not generated VAPID keys yet",
    "push.denied": "Notification permission was not granted",
    "push.enabled": "Push notifications enabled",
  },

  zh: {
    "app.title": "neutrino · Claude Code 遥控器",

    "common.retry": "重试",
    "common.cancel": "取消",
    "common.close": "关闭",
    "common.save": "保存",
    "common.saved": "已保存",
    "common.copied": "已复制",
    "common.copy": "复制",
    "common.copyFailed": "复制失败，请手动选择",
    "common.copyMarkdown": "已复制 Markdown",
    "common.copyFailedShort": "复制失败",
    "common.node": "node",
    "common.offline": "离线",
    "common.online": "在线",
    "common.offlineSuffix": "（离线）",
    "common.untitled": "未命名会话",
    "common.back": "返回",
    "common.edit": "编辑",
    "common.downloadMd": "下载 .md",

    "nav.home": "机器",
    "nav.sessions": "会话",
    "nav.reports": "日报",
    "nav.settings": "我的",
    "nav.inboxAria": "通知",
    "nav.settingsAria": "设置",

    "status.running": "运行中",
    "status.waiting": "等你确认",
    "status.idle": "空闲",
    "status.ended": "已结束",
    "status.failed": "异常",
    "status.offline": "离线",
    "status.unknown": "未知",

    "time.justNow": "刚刚",

    "login.tagline": "Claude Code 的遥控器。请登录你的自托管 hub。",
    "login.password": "管理员密码",
    "login.submit": "登录",
    "login.expiredMessage": "登录已过期，请重新登录",
    "login.expiredError": "登录已过期",
    "login.failed": "登录失败",
    "login.loggedOut": "已退出",

    "error.title": "出了点问题",
    "error.requestFailed": "请求失败",
    "error.readFailed": "读取失败",

    "home.eyebrow": "指挥台",
    "home.title": "继续",
    "home.subtitle": "所有机器上的 Claude 会话，都在这里。",
    "home.newSession": "＋ 新建",
    "home.machines": "机器",
    "home.enroll": "接入机器",
    "home.emptyRecent": "还没有会话。接入一台机器，然后开始第一条会话。",
    "home.emptyNodes": "还没有机器。先接入你的第一台。",
    "home.runningChip": "{count} 运行",
    "home.waitingChip": "{count} 待确认",
    "home.sessionCount": "{count} 个会话",

    "node.memoryUsage": "内存 {used}/{total}",
    "node.loadLabel": "负载",

    "sessions.all": "全部会话",
    "sessions.emptyNode": "这台机器还没有会话。",
    "sessions.emptyAll": "还没有会话。",
    "sessions.subtitleNode": "这台机器上的原生 Claude 会话",
    "sessions.subtitleAll": "所有机器上的原生 Claude 会话",

    "session.fallbackTitle": "会话",
    "session.terminal": "终端",
    "session.resume": "继续",
    "session.noTranscript": "无对话记录",
    "session.readOnly": "只读",
    "session.stop": "停止",
    "session.terminalPanelTitle": "终端",
    "session.terminalCollapse": "收起",
    "session.terminalHint": "完整 tmux 终端；Esc / 方向键 / 数字键都可以用。",
    "session.messagesError": "消息读取失败：{error}（节点可能离线，可稍后刷新或直接 SSH）",
    "session.composer.waitingPlaceholder": "等待确认中，请先处理上方选项",
    "session.composer.placeholder": "输入消息…",
    "session.composer.noTranscriptPlaceholder": "此会话没有对话记录，无法继续",
    "session.composer.endedPlaceholder": "会话已结束，点「继续」恢复",
    "session.composer.waitingNote": "等待你确认：使用上方按钮或打开终端，Claude 不会自动选择。",
    "session.composer.hint": "Enter 发送 · Shift+Enter 换行",
    "session.composer.notRunning": "会话未运行",
    "session.toastWaiting": "请先处理确认选项",
    "session.resumed": "已恢复",
    "session.stopped": "已停止",
    "session.stopConfirm": "停止这个会话？transcript 会保留，可稍后继续。",
    "session.approval.title": "⚠ 需要你确认",
    "session.approval.body": "Claude 正在终端里等待你的选择。选择会以按键发到原始终端。",
    "session.approval.openTerminal": "打开原始终端处理",
    "session.approval.externalOnly": "这个会话不是在 neutrino 的 tmux 中启动的，只能读取；请回到原始终端处理。",
    "session.approval.viewScreen": "查看终端屏幕",
    "session.approval.screenFailed": "读取屏幕失败，请打开终端。",

    "messages.thinking": "思考过程",
    "messages.toolFallback": "tool",
    "messages.toolError": "工具错误",
    "messages.toolOutput": "工具输出",
    "messages.roleUser": "你",
    "messages.roleAssistant": "Claude",
    "messages.sidechain": "· 子代理",
    "messages.emptyNoTranscript": "没有找到这个会话的对话记录（transcript）。它可能启动时就退出了，无法继续。",
    "messages.empty": "还没有消息。会话可能刚刚启动，或还在等待 Claude 的第一次回复。",

    "newSession.title": "新建会话",
    "newSession.node": "机器",
    "newSession.cwd": "项目目录",
    "newSession.cwdPlaceholder": "/home/you/project",
    "newSession.cwdHint": "必须是该机器允许的目录。默认允许用户 home 下的路径。",
    "newSession.prompt": "首条提示词（可选）",
    "newSession.promptPlaceholder": "把今天要做的事交给 Claude…",
    "newSession.model": "模型",
    "newSession.modelDefault": "跟随机器配置",
    "newSession.permission": "权限",
    "newSession.permissionDefault": "默认",
    "newSession.permissionAcceptEdits": "自动接受编辑",
    "newSession.permissionPlan": "计划模式",
    "newSession.permissionManual": "手动确认",
    "newSession.permissionDontAsk": "不询问",
    "newSession.permissionAuto": "自动",
    "newSession.permissionBypass": "跳过权限（危险）",
    "newSession.start": "启动",
    "newSession.noNodes": "请先接入一台机器",
    "newSession.bypassConfirm": "跳过权限会允许 Claude 执行任意命令，确定？",

    "enroll.title": "接入机器",
    "enroll.body": "在目标机器上执行下面这条命令。接入码 10 分钟内有效，只能使用一次。",
    "enroll.copyCommand": "复制命令",
    "enroll.hint": "安装后 node 会以你的 Unix 用户运行，并使用该用户的 Claude 会话与 tmux；不会以 root 运行。",

    "reports.eyebrow": "跨机器",
    "reports.title": "日报",
    "reports.subtitle": "先在机器上提取事实，再让任意一台机器的 Claude Code 按你的模板成稿。",
    "reports.configSummary": "生成设置 · 模板 / 消息 / 机器",
    "reports.machineLabel": "用哪台机器上的 Claude Code",
    "reports.machineNone": "不调用 Claude（只生成事实草稿）",
    "reports.machineHint": "无工具模式运行，不写入会话记录；不选则只生成事实草稿。",
    "reports.templateLabel": "日报模板（Markdown，可用 {{date}}）",
    "reports.templatePlaceholder": "# 工作日报 · {{date}}",
    "reports.promptLabel": "额外消息 / 要求（可选）",
    "reports.promptPlaceholder": "例如：按项目归类，突出风险和明天计划，语气简洁；不要出现“今天”。",
    "reports.saveSettings": "保存设置",
    "reports.generate": "生成",
    "reports.noHistory": "暂无历史日报",
    "reports.empty": "还没有日报。选好机器、调整模板，点生成。",
    "reports.metaGenerated": "由 {author} 的 Claude 生成{model}",
    "reports.metaDraft": "事实草稿（未调用大模型）",
    "reports.generating": "Claude 正在按模板成稿…已等待 {seconds} 秒，通常需要 30–90 秒。",
    "reports.extracting": "正在提取各机器的事实，并让 Claude 按模板成稿…通常需要 30–90 秒。",
    "reports.generateFailed": "生成失败：{error}",
    "reports.generateFailedToast": "生成失败",
    "reports.timeout": "生成超时，请稍后重试",
    "reports.needFirst": "先生成一份日报",
    "reports.settingsSaved": "设置已保存",
    "reports.generatedBy": "已由 {author} 的 Claude 生成",
    "reports.generatedDraft": "已生成事实草稿",

    "inbox.eyebrow": "收件箱",
    "inbox.title": "通知",
    "inbox.subtitle": "来自所有机器的等待确认与完成提醒。",
    "inbox.empty": "暂时没有通知。Claude 需要你或任务完成时会出现在这里。",
    "inbox.unread": "未读",

    "settings.eyebrow": "自托管",
    "settings.title": "我的",
    "settings.subtitle": "单用户 · 自托管 · 会话不离开机器。",
    "settings.machinesCount": "{total} 台机器，{online} 台在线",
    "settings.notifications": "通知",
    "settings.pushTitle": "推送通知",
    "settings.pushEnabledDesc": "已启用浏览器推送",
    "settings.pushDisabledDesc": "启用后，等待确认和任务完成会推到这台设备。",
    "settings.pushEnabled": "已启用",
    "settings.pushEnable": "启用",
    "settings.pushChannelTitle": "通知通道",
    "settings.pushChannelDesc": "Web Push（iOS 需添加到主屏幕）· 可选 Bark webhook 在 hub 配置中设置。",
    "settings.versionTitle": "版本与升级",
    "settings.about": "关于",
    "settings.aboutDesc": "一个 neu 二进制：hub + node + CLI。数据只存在你的机器上。",
    "settings.deviceTitle": "登录设备",
    "settings.deviceDesc": "当前浏览器已登录为 admin。退出后需要密码重新登录。",
    "settings.logout": "退出",
    "settings.languageTitle": "语言",
    "settings.languageDesc": "即时生效，并在这台设备上记住。",
    "settings.languageEn": "英语",
    "settings.languageZh": "中文",

    "update.checking": "正在检查更新…",
    "update.checkFailed": "检查更新失败：{error}",
    "update.available": "可升级到 {version}",
    "update.devBuild": "开发构建",
    "update.latest": "最新",
    "update.noRelease": "未获取到发布版本",
    "update.commit": "commit {commit}",
    "update.latestVersion": "最新 {version}",
    "update.checkedAt": "检查于 {time}",
    "update.releases": "releases: {repo}",
    "update.checkButton": "检查更新",
    "update.upgradeRestart": "升级并重启",
    "update.autoUpdate": "自动升级",
    "update.noBinary": "hub 无该平台二进制",
    "update.lastSeen": "最近在线 {time}",
    "update.upgrade": "升级",
    "update.noNodes": "还没有接入机器。",
    "update.hubRestartConfirm": "升级 hub 并自动重启？正在运行的任务会中断，页面会自动重连。",
    "update.upgradingTo": "正在升级到 {version} 并重启…",
    "update.hubUpgraded": "hub 已升级，刷新页面",
    "update.hubRestartTimeout": "hub 未在 30 秒内重启，请手动检查服务",
    "update.nodeFallback": "节点",
    "update.nodeConfirm": "升级 {name} 的 neu 到最新版本？节点会自动重启，tmux 会话不受影响。",
    "update.nodeUpgrading": "{node} 正在升级到 {version}…",

    "push.unsupported": "此浏览器不支持 Web Push（iOS 需先添加到主屏幕）",
    "push.noVapid": "hub 尚未生成 VAPID 密钥",
    "push.denied": "通知权限未授予",
    "push.enabled": "推送已启用",
  },
};

let currentLang = "en";
const listeners = new Set();

function defaultStorage() {
  try {
    return typeof localStorage !== "undefined" ? localStorage : null;
  } catch (_) {
    return null;
  }
}

// "zh", "zh-CN", "zh_TW" -> "zh"; any other tag -> "en"; empty -> "".
export function normalizeLang(value) {
  const tag = String(value ?? "").trim().toLowerCase();
  if (!tag) return "";
  return tag === "zh" || tag.startsWith("zh-") || tag.startsWith("zh_") ? "zh" : "en";
}

function navLangs(nav) {
  if (!nav) return [];
  const list = Array.isArray(nav.languages) ? nav.languages.filter((x) => typeof x === "string" && x) : [];
  if (list.length) return list;
  return typeof nav.language === "string" && nav.language ? [nav.language] : [];
}

// Priority: ?lang= > localStorage > navigator.languages/language > "en".
// Dependencies are injectable so this can be tested outside a browser.
export function resolveLang(deps = {}) {
  const search = "search" in deps
    ? deps.search
    : (typeof location !== "undefined" ? location.search : "");
  const storage = "storage" in deps ? deps.storage : defaultStorage();
  const nav = "navigator" in deps
    ? deps.navigator
    : (typeof navigator !== "undefined" ? navigator : null);

  let params;
  try {
    params = typeof search === "string" || !search ? new URLSearchParams(search || "") : search;
  } catch (_) {
    params = new URLSearchParams("");
  }
  const fromURL = normalizeLang(params.get("lang"));
  if (fromURL) return fromURL;

  let stored = "";
  try {
    stored = storage ? storage.getItem(LANG_KEY) : "";
  } catch (_) {}
  const fromStorage = normalizeLang(stored);
  if (fromStorage) return fromStorage;

  for (const tag of navLangs(nav)) {
    const lang = normalizeLang(tag);
    if (lang) return lang;
  }
  return "en";
}

export function getLang() {
  return currentLang;
}

// Missing keys fall back to English, then to the key itself.
export function t(key, vars) {
  const table = messages[currentLang] || messages.en;
  let str = table[key];
  if (str === undefined) str = messages.en[key];
  if (str === undefined) return key;
  if (vars && typeof vars === "object") {
    str = str.replace(/\{(\w+)\}/g, (match, name) => (
      vars[name] === undefined || vars[name] === null ? match : String(vars[name])
    ));
  }
  return str;
}

export function setLang(lang, deps = {}) {
  const next = normalizeLang(lang) || "en";
  currentLang = next;
  const storage = "storage" in deps ? deps.storage : defaultStorage();
  try {
    if (storage) storage.setItem(LANG_KEY, next);
  } catch (_) {}
  if (typeof document !== "undefined") {
    document.documentElement.lang = next;
    document.title = t("app.title");
  }
  for (const fn of listeners) {
    try { fn(next); } catch (_) {}
  }
  return next;
}

export function onLangChange(fn) {
  listeners.add(fn);
  return () => listeners.delete(fn);
}
