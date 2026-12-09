# neutrino（中微子）· 产品设计

> 把 `ssh → tmux → cd → claude` 收进一个界面。
> 不造新 Agent，只做原生 Claude Code 的遥控器。

**版本** v0.1 设计稿 · 2026-12-04 · 面向 MVP
**实现** MVP 已按本设计落地；运行、测试与维护见 [README.zh-CN.md](README.zh-CN.md)，用户手册见 [USER_GUIDE.md](USER_GUIDE.md)。
**名字** 中微子几乎不与物质作用，却能穿过整个地球。neutrino 也想轻到无感，却能穿透 NAT、VPN 和多台机器，把指令送到该去的地方。

---

## 1. 问题：不是缺 Agent，是缺遥控器

### 1.1 现状

| 步骤 | 现在每天在做的事 | 摩擦 |
| --- | --- | --- |
| 1 | 打开终端 | 换设备就做不到 |
| 2 | `ssh cloud-01`（记别名） | 每次都要重新进入上下文 |
| 3 | `tmux attach` / 新建会话 | 不知道哪个会话在等我 |
| 4 | `cd ~/work/project` | 路径靠记忆 |
| 5 | `claude --resume` / `claude agents` | 会话列表散落各机器 |
| 6 | 输入提示词，等结果 | 离开电脑就失联 |
| 7 | 在 3 台云服务器 + 1 台 3090 上重复 | 每天 ×N |
| 8 | 挨个登录让 Claude 总结，手工拼日报 | 30–60 分钟，纯耗损 |

### 1.2 三个根因

试用 Sesori、Paseo 的经历暴露的不是功能缺失，而是三类必须避开的坑（不一定都是它们的内因，但一定是这个产品不能重蹈的覆辙）：

1. **会话分裂** —— 工具自建 session store，在它里面创建的会话，原生 `claude --resume` 看不到。
2. **数据搬家** —— 把 transcript / 文件同步到远端服务器，慢、冲突、难调试，还制造隐私暴露面。
3. **重造 Agent** —— 用 API / headless 重新包装一层交互，丢掉原生权限确认、斜杠命令、插件与 hooks，最后陷入兼容性泥潭。

### 1.3 三条不可妥协的约束

| 约束 | 含义 | 设计后果 |
| --- | --- | --- |
| **会话必须原生** | 每一条会话都是 Claude Code 自己的 session | 用真实 `claude` CLI，指定原生 session UUID |
| **数据不搬家** | transcript、代码、产物永远留在原机器 | 不做文件同步，按需读取、流式呈现 |
| **随时可逃逸** | 产品挂了也能回到命令行继续干活 | 底层用 tmux，SSH 上去 `tmux attach` 即可 |

**结论：neutrino 是一个控制面，不是新的运行时。** 它只做三件事：找到机器上的原生会话、把终端安全地搬到手边、在需要你的时候叫你。

---

## 2. 产品定义

### 2.1 定位

> 对同时管理多台开发机、重度使用 Claude Code 的工程师，
> **neutrino** 是一个自托管的轻量控制面，
> 把分散在各机器上的原生 Claude 会话统一到手机和电脑上。
> 与自建会话体系的工具不同，它不搬运数据、不改变工作方式，
> 并且随时可以退回 `ssh + tmux`。

一句话给朋友解释：**“Claude Code 的遥控器，装在自己服务器上。”**

### 2.2 设计原则

| 原则 | 意味着 | 明确不做 |
| --- | --- | --- |
| **原生优先** | 会话、提示词、权限、插件、MCP、skills 全部走原生 CLI | 不实现自己的 Agent 循环 |
| **零同步** | 数据原地不动，界面按需拉取 | 不云备份 transcript，不做多端合并 |
| **可逃逸** | 任何一层挂掉，命令行都能接管 | 不把会话锁在私有格式里 |
| **单二进制** | 一个 `neu` 同时是 hub / node / CLI | 不引入 Docker、Redis、Node 运行时 |
| **少即是多** | 4 个一级入口，默认零配置 | 不做 IDE、文件管理器、团队权限 |

### 2.3 是什么 / 不是什么

| 是 | 不是 |
| --- | --- |
| 多机器 Claude 会话的统一入口 | 云端 IDE / 代码编辑器 |
| 手机上的“查看 + 审批 + 继续” | 把模型 API 再代理一层 |
| 走原生 hooks 的通知中心 | 会话内容同步盘 |
| 一键汇总工作事实的日报工具 | 自动替你批准权限的机器人 |
| 单用户、自托管、可离线演进 | 多租户 SaaS |

### 2.4 和已有路径的关系

| 路径 | 它解决什么 | 缺口 |
| --- | --- | --- |
| `ssh + tmux + claude` | 完全可控，可逃逸 | 无法在移动端使用、无通知、无跨机器总览、日报靠手工 |
| 官方 `claude --remote-control` | 原生单会话远程接管 | 需以该模式启动，偏“单会话”；不覆盖机器/项目/日报，且依赖 claude.ai |
| Sesori / Paseo | 跨端使用 Agent | 你遇到的同步慢、原生会话不可见、稳定性问题；neutrino 的对策是「不搬家 + 不用私有会话格式」 |
| VS Code / Desktop | 本机体验完整 | 每台机器都要开 GUI，无法统一指挥船队 |

neutrino 不否定它们：单个紧急会话用官方 Remote Control 完全合理。neutrino 补的是**船队层**——所有机器、所有原生会话、通知和日报，并且完全自托管。

### 2.5 成功标准

- 早上从打开手机到在某台机器上输入提示词：**≤ 3 次点击、≤ 15 秒**。
- 新建的会话，在该机器上 `claude --resume` **100% 可见、可继续**。
- Claude 需要审批或任务完成，**≤ 5 秒**推到手机。
- 日报从“逐个登录 + 手工拼”变成**一次点击 + 2 分钟编辑**。
- node 常驻内存 **< 30 MB**，安装 **< 1 分钟**，升级只替换一个文件。
- 连续使用一周，**不需要为了查看进度而手动 SSH**。

---

## 3. 用户与场景

**唯一目标用户（MVP）**：你自己——一个人维护 3 台云服务器 + 1 台 GPU 台式机，Claude Code 是主要生产力，工作内容跨合规评测、模型实验和业务迭代。

| 场景 | 现在 | 用 neutrino |
| --- | --- | --- |
| **早晨续上昨天** | 开终端 → ssh → tmux → cd → `claude --resume` | 打开 PWA，首页「继续」卡片一点即回 |
| **白天盯多个任务** | 挨个 ssh 看哪个在跑 | 机器卡片直接显示：运行中 / 等你确认 / 空闲 |
| **地铁上被阻塞** | 无法处理，任务干等 | 推送弹出，点开看到审批选项，一点放行 |
| **3090 跑实验** | 登录看日志、等结果 | 手机看终端，完成后收推送 |
| **写日报** | 挨个让 Claude 总结 → 复制 → 润色 | 一键生成事实草稿，可选 AI 润色，复制即走 |
| **周末临时改个东西** | 找电脑、开 VPN、开终端 | 手机浏览器 30 秒搞定 |

产品气质：深色优先、等宽字体、一个青绿色强调色；文案短、不用感叹号；状态永远比操作显眼；动画 ≤ 150ms。图标是一枚细圆环加一个点——中微子事件。

---

## 4. 信息架构与体验

### 4.1 对象模型

```
Node（一台机器）
 └─ Project（一个 cwd，按需聚合，不单独配置）
     └─ Session（一条原生 Claude 会话，UUID 唯一）
         ├─ Turn / Message（来自 ~/.claude/projects/**/*.jsonl）
         ├─ Terminal（tmux 里的实时 PTY）
         └─ Notification（等待审批 / 完成 / 异常）
Report（跨机器的日报，按天生成）
```

核心只有四个词：**机器、会话、终端、日报**。没有 workspace、pipeline、agent 编排这些中间概念。

### 4.2 导航

手机底部 4 个入口：**机器 / 会话 / 日报 / 我的**；右上角铃铛进入收件箱。
桌面端同一套 PWA，自动变三栏：机器列表 ｜ 会话列表 ｜ 对话 + 终端。

首页最上方不是机器列表，而是**「继续」**——最近 24 小时用过的 3 条会话，跨机器混排。因为你每天打开它的第一个动作，几乎总是“回到昨天那个任务”。

### 4.3 关键界面

**首页（手机）**

```
┌──────────────────────────────┐
│ neutrino              ● 2  ⚙ │
│                              │
│ 继续                          │
│ ┌──────────────────────────┐ │
│ │ cloud-01 · 合规评测       │ │
│ │ 修复导出接口的权限校验     │ │
│ │ 昨天 18:42 · 空闲      →  │ │
│ └──────────────────────────┘ │
│ ┌──────────────────────────┐ │
│ │ gpu-3090 · 视频评测实验    │ │
│ │ Qwen-VL 量化推理对比       │ │
│ │ 昨天 16:10 · 已结束    →  │ │
│ └──────────────────────────┘ │
│                              │
│ 机器                          │
│ ● cloud-01    2 运行 1 待确认 │
│ ● gpu-3090    1 运行          │
│ ○ cloud-02    离线 3h         │
│ ＋ 接入新机器                  │
│                              │
│  机器    会话    日报    我的  │
└──────────────────────────────┘
```

**会话页（手机）**

```
← cloud-01 / 合规评测系统
┌ 修复导出接口的权限校验 ──────┐
│ ● 等你确认 · 10:32           │
│                              │
│ 你   把导出接口加上权限校验，  │
│      按角色过滤。             │
│ Claude  我先看现有实现……      │
│ ┌ Bash ────────────────────┐ │
│ │ pytest tests/test_export │ │
│ │ ⌄ 查看输出                │ │
│ └──────────────────────────┘ │
│                              │
│ ⚠ 需要你确认                  │
│ 允许运行以下命令？             │
│ [ 1 允许一次 ] [ 2 总是允许 ]  │
│ [ 3 拒绝 ]      [ 查看终端 ]   │
│                              │
│ [ 输入消息… ]            ↑   │
│ Esc  Tab  ↑↓  Enter  Ctrl-C  │
└──────────────────────────────┘
```

**桌面端**：左栏机器 + 会话树，中栏对话，右栏可折叠终端；键盘 `⌘K` 搜索所有会话，`⌘↩` 发送，`Esc` 回到列表。

**接入引导（3 步）**

1. 在 cloud-01 上（域名解析好后）执行 `neu hub init`，拿到 `https://hub.example.com` 和只打印一次的管理员密码。
2. 浏览器打开，输入密码登录（MVP 暂不实现 passkey/TOTP），进入空状态。
3. 点「接入机器」，得到一行命令；在每台机器执行：
   `curl -fsSL https://hub.example.com/install.sh | sh -s -- --code XXXX`
   机器自动出现在列表里，通常 10 秒内上线。

### 4.4 三条交互铁律

1. **状态优先于操作**：任何列表都先回答“它现在怎么样”，再提供按钮。
2. **危险动作必须二次确认**：停止会话、跳过权限、删除机器。
3. **原始终端永远只差一下**：每个会话页右上角都能切到完整 xterm；审批解析失败时自动回退到终端 + 数字键。

---

## 5. 功能范围

### 5.1 MVP（P0）

| 模块 | 能力 | 验收标准 |
| --- | --- | --- |
| **机器** | 一行命令接入、在线状态、CPU/内存/磁盘/GPU 概览、版本与延迟 | 4 台机器 5 分钟内全部上线 |
| **会话发现** | 扫描原生 transcript，展示历史会话；识别本产品运行中的 tmux 会话 | 任何原生会话都能在列表中找到 |
| **新建会话** | 选机器 → 选目录 → 可选模型/权限模式 → 首条提示词 | 3 次点击创建，原生可 resume |
| **恢复会话** | 历史会话一键 `claude --resume`；运行中的直接 attach | 断线、重启后不丢会话 |
| **对话视图** | Markdown、工具调用卡片、思考折叠、分页、实时追加 | 手机可读，1000+ 条消息不卡 |
| **终端视图** | xterm.js、自动重连、快捷键盘、滚动回看 | 能完成权限弹窗、TUI 操作 |
| **输入** | 多行/中文粘贴、发送队列提示、斜杠命令、快捷控制键 | 不破坏原生命令行语义 |
| **状态** | 运行 / 等你确认 / 空闲 / 已结束 / 异常 / 离线 | 与终端实际状态一致 |
| **审批** | 解析编号选项与 y/n，生成按钮；失败回退终端 + 数字键；永不自动选择 | 真实权限弹窗可一键处理 |
| **通知** | Web Push + Bark，审批/完成/异常，免打扰，去重，深链；覆盖你手动 SSH 发起的会话 | P95 < 5 秒到达 |
| **日报（基础）** | 按天跨机器提取事实、生成可编辑 Markdown、复制 | 2 分钟内完成一份草稿 |
| **安全** | 单用户登录、设备管理、审计日志、一键停止、HTTPS | 无未授权入口 |

### 5.2 紧随其后（P1）

- 日报增强：AI 润色（`claude -p` 本地执行、预算上限）、定时 18:30 生成、历史版本。
- 纳管原生后台会话：读取 `claude agents --json`，通过 `claude attach` 接管，不重复造轮子。
- 目录选择器 / 收藏项目 / SSH config 批量接入。
- 审批选项解析适配多个 Claude Code 版本。
- 手机扫码登录、PWA 安装引导、离线缓存会话列表。

### 5.3 明确不做（MVP）

- 代码编辑、diff、文件树、图片/视频产物预览（V2 再考虑）。
- 多用户、团队、分享链接、RBAC。
- 代理模型 API、自己调度 Agent、自动批准权限。
- 云端备份、跨机器文件同步、会话内容上传第三方。
- Windows 节点（Linux + macOS 足够；WSL 按 Linux 处理）。

---

## 6. 关键流程

### 6.1 早晨继续昨天的会话

1. 打开 PWA（已登录，冷启动 < 1s）。
2. 首页「继续」卡片显示最近会话与状态。
3. 点击 → hub 找到 node → 若 tmux 还活着，直接 attach；若已结束，node 启动 `claude --resume <uuid>`。
4. 进入对话页，拉取最近 100 条消息；同时后台 attach 终端。
5. 输入提示词 → 正常继续。

**全程 2 次点击**（打开 PWA 算一次，点卡片算一次）。

### 6.2 从手机新建一个任务

1. 机器页点「＋ 新建会话」，选机器（默认上次使用的）。
2. 选目录：最近项目优先，也可输入路径（限制在允许的根目录内）。
3. 可选：模型、权限模式、会话名。默认全部跟随该机器原生配置。
4. 输入首条提示词，发送。
5. node 生成 UUID，建 tmux 会话，启动原生 `claude --session-id <uuid>`；
   收到 `SessionStart` hook（或以终端出现输入框为兜底）后，把提示词通过 tmux buffer 粘贴并回车。
6. 页面自动切成对话流，状态变为「运行中」。

### 6.3 被阻塞 → 手机审批

1. Claude 需要权限，触发 `Notification` hook。
2. node 截取终端最后 40 行，解析出 `1. 允许一次 / 2. 总是允许 / 3. 拒绝`。
3. 推送：「cloud-01 · 合规评测：等待你确认」。
4. 点开 → 审批卡片显示真实选项和命令摘要。
5. 点「允许一次」→ node 向 tmux 发送对应按键（版本适配；失败则显示终端和数字键盘）。
6. hook 后续事件把状态改回「运行中」，卡片消失。

**neutrino 永远不自动选择。** 解析不到选项时，只展示终端，不猜。

### 6.4 日报

> 基础版为 P0（手动生成）；定时与 AI 润色为 P1。

1. 点「生成今天的日报」或等到 18:30 定时触发。
2. hub 并发请求每台在线 node 的 `digest`。
3. node 扫描当天 transcript，提取事实：谁在哪个项目、做了什么、改了哪些文件、跑了什么命令、结果/报错、git 提交与未提交变更。**这一步不调用任何 LLM。**
4. hub 按机器/项目合并成 Markdown 草稿，手机上可编辑。
5. 可选「AI 润色」：在任一台 node 上执行一次 `claude -p --safe-mode --tools "" --model haiku --max-budget-usd 1`，只以事实 JSON 为输入，输出润色稿；显示改了什么。
6. 复制 / 下载 `.md`；历史保存在 hub。

---

## 7. 技术设计

### 7.1 总体架构

```
        手机 / 平板 / 笔记本（PWA，同一套代码）
                    │  HTTPS + WSS（只暴露 443）
                    ▼
     ┌─────────────────────────────────────┐
     │ hub（部署在 cloud-01，内置 autocert TLS）│
     │ 登录 · 节点路由 · 会话索引缓存         │
     │ bbolt · Web Push · 审计 · 日报         │
     └──────────────▲──────────────────────┘
                    │  node 主动出站 WSS（无需公网端口）
        ┌───────────┼────────────┬──────────────┐
        │           │            │              │
   node cloud-01  node cloud-02  node gpu-3090  node macbook（可选）
        │           │            │
   tmux + 原生 claude（所有 node 同构）
   ~/.claude/projects/**/*.jsonl
```

- **hub 与 node 是同一个二进制**的两个子命令，部署形态是两个 systemd 服务。hub 所在的 cloud-01 同时跑一个 node，互不依赖。
- **node 只主动外连**，不需要公网 IP、不需要开端口，天然适配 NAT 和 AnyLink VPN 后的台式机。
- **hub 不存会话原文**，只缓存元数据；transcript 永远在 node 上。日报是用户主动生成的派生内容，可关闭留存。

### 7.2 为什么是 tmux，而不是自建进程管理

- tmux 在 Linux 服务器上通常已预装，macOS 也只需一条 `brew install tmux`。
- 断线、关笔记本、hub 挂掉，tmux 里的 claude 都继续跑。
- 用户可以直接 `tmux attach` 看到完全相同的东西——这是最硬的逃生通道。
- 多客户端、滚动回看、窗口尺寸都有成熟语义；node 只是又一个客户端。
- 原生 `claude --bg` / `claude agents` 很有潜力，但版本较新、attach 语义尚需验证。MVP 把 tmux 作为**新建会话的运行时**，同时把 `claude agents --json` 里已有的后台会话作为一等公民**纳管**（P1），绝不另造一套。

**边界要说清楚**：不是 neutrino 启动、也不在 tmux 里的交互式会话（例如你直接 SSH 跑着的 `claude`），neutrino 只做“可见 + 可通知”（读 transcript、收 hooks），不会强行抢它的终端；等它空闲后，才允许一键 `--resume` 到新的 tmux 会话里。

### 7.3 会话身份与生命周期

| 事项 | 做法 |
| --- | --- |
| 会话 ID | node 生成 UUID v4，启动时传 `claude --session-id <uuid>` |
| 原生可见 | transcript 落在 `~/.claude/projects/<encoded-cwd>/<uuid>.jsonl`，`claude --resume <uuid>` 可直接续 |
| tmux 名称 | `neu-<uuid 前 8 位>` |
| 会话名 | 启动参数 `-n <title>`；优先展示原生 `ai-title` 记录 |
| 映射状态 | node 本地 `state.json` 记录 uuid ↔ tmux ↔ cwd；丢失可从 tmux 与 transcript 重建 |
| 恢复 | 已结束：`claude --resume <uuid>` 起新 tmux；运行中：attach |
| 结束 | 默认只杀 tmux（transcript 保留）；「删除」不在 MVP |
| 重启 | 机器重启后 tmux 消失，列表仍从 transcript 恢复，一键续上 |

启动参数不拼 shell 字符串：node 将参数写入 0600 的 spec 文件，由 `neu __run <spec>` 以 argv 方式 exec `claude`，避免注入。

### 7.4 终端流与输入

- **实时输出**：node 用 PTY 执行 `tmux attach -t neu-xxxx`，字节流经 WSS 转发到 xterm.js。
- **首屏回看**：连接时先 `tmux capture-pane -p -e -S -1000`，再切到实时流，避免重复。
- **输入**：文本走 `tmux load-buffer -`（stdin）+ `paste-buffer` + `send-keys Enter`，正确处理中文、多行、粘贴，也避免内容出现在进程参数里；控制键单独 `send-keys`（`Escape`、`C-c`、`Up` 等）。
- **移动端**：xterm.js 懒加载；快捷键盘一行（Esc / Tab / ↑↓ / Enter / Ctrl-C / 1-9 / y / n）；终端字号可调。
- **断线**：客户端自动重连 + 快照重放；状态栏显示「重连中」，不假装在线。
- **多端同时看**：node 持有单个 PTY，广播给多个客户端；尺寸以最近活跃客户端为准。

### 7.5 对话流与状态

**transcript 解析**
- 只依赖稳定字段：`type`、`message`、`sessionId`、`cwd`、`uuid`、`timestamp`、`isSidechain`；未知类型直接忽略，向前兼容。
- 流式 `assistant` 片段按 `message.id` 合并；工具调用与 `tool_result` 配对成卡片；子代理（`isSidechain`）折叠展示；`ai-title` 作为会话标题。
- 首次加载最后 100 条，向上分页；列表虚拟化；node 维护增量索引，避免每次全文件扫描。默认展示最近 7 天，可搜索全部历史。
- 实时更新：MVP 由前端每 2 秒轮询；V1 再加 fsnotify 事件 tail（按字节偏移、处理增长/压缩/重写）。

**状态机**

| 来源 | 映射状态 |
| --- | --- |
| `SessionStart` / `UserPromptSubmit` / `PreToolUse` / `PostToolUse` | 运行中 |
| `Notification` 且消息为权限请求 | 等你确认 |
| `Notification` 且消息为空闲提醒 | 空闲 |
| `Stop` | 空闲（本轮完成） |
| `SessionEnd` / tmux pane dead | 已结束 |
| pane dead 且退出码非 0 | 异常 |
| `claude agents --json` 的 `blocked / running / done / failed` | 一一映射 |
| node 心跳丢失 | 离线（任务仍在跑） |
| 5 分钟无事件、无输出 | 空闲（低置信） |

**hooks 安装**
- 写入用户级 `~/.claude/settings.json`：`Notification`、`Stop`、`SessionStart`、`SessionEnd`、`UserPromptSubmit`、`PreToolUse`、`PostToolUse`。
- 合并而非覆盖，先备份，可一键卸载；重复执行幂等。
- hook 命令是 `neu hook`：读 stdin JSON，500ms 超时投递到 node 的 Unix socket，**永远 exit 0**，绝不阻塞 Claude。
- 好处：即使你直接 SSH 跑 `claude`，手机也能收到通知——纳管所有会话，而不是只服务自己创建的。

**审批解析**
- 收到 `Notification` 时截取屏幕最后 40 行，识别编号选项（`1.` / `❯ 1.`）和 `(y/n)`。
- 生成审批卡片；点击发送对应按键。按键序列按 Claude Code 版本适配，并用真实 TUI 的黄金快照做测试。
- 解析失败 → 显示原始屏幕 + 数字键盘 + 「查看终端」，不做任何猜测。

### 7.6 通知链路

```
Claude Code hook
   → neu hook（stdin JSON，< 500ms，exit 0）
   → node Unix socket
   → hub（持久化 inbox + 去重 + 免打扰）
   → Web Push（PWA） 或 Bark / 通用 webhook
```

- 同一会话同类事件 60 秒内去重；「等待确认」优先于「完成」。
- 推送内容尽量短：机器 · 项目 · 原因；默认不带代码/提示词正文。
- 深链 `https://hub/s/<node>/<session>`；冷启动登录后直达。
- iOS 需 16.4+ 且「添加到主屏幕」才支持 Web Push；Bark 作为一键可选的退路。
- hub 离线时 node 本地有界队列；恢复后只补推最近 5 分钟的事件，不轰炸。

### 7.7 日报管线

- node 侧纯本地事实提取，输入：时间窗内 transcript、`git log`、`git diff --stat`、工具调用与错误；输出紧凑 facts JSON。
- hub 合并、按项目分组、生成 Markdown 草稿；所有内容可编辑。
- 成稿严格可选：用户选择任意在线节点，hub 在本地拼 prompt（模板 + 额外消息 + 事实清单），通过 `MethodReport` RPC 让该节点执行一次 `claude -p --safe-mode --tools "" --no-session-persistence`。`--safe-mode` 关闭 CLAUDE.md/skills/plugins/hooks；`--tools ""` 禁止一切工具；`--no-session-persistence` 不写 transcript，所以不会出现在会话列表、也不会污染第二天的 digest。子进程另带 `NEUTRINO_HOOK_DISABLED=1`，`neu hook` 读到该变量直接退出，双保险。提示词要求只使用事实、不得编造，并直接输出 Markdown。
- 模板与额外消息由用户配置，支持 `{{date}}`；与所选节点/模型一起存在 hub 的 bbolt 中（`settings` bucket），跨设备同步。
- 存储在 hub 的嵌入式 KV（bbolt）；默认保留 180 天，可关。
- 无 AI 也能用——这是它比“让 Claude 重读所有聊天”更可控的地方。

### 7.8 数据模型（hub 嵌入式 KV）

不引入 SQL 引擎。数据量是“4 台机器、一个人”，单文件 KV 足够；少一个 CGO/大型依赖，也少一类注入面。

| bucket | key | value |
| --- | --- | --- |
| `devices` | device_id | name, token_hash, last_seen, revoked_at |
| `nodes` | node_id | name, hostname, version, token_hash, last_seen, info_json |
| `sessions` | `node_id/session_id` | cwd, title, status, source, last_active |
| `notifications` | `unix_ms/id` | node_id, session_id, kind, title, body, read_at |
| `push_subs` | `device_id/endpoint_hash` | endpoint, keys, ua |
| `reports` | `YYYY-MM-DD` | markdown, facts_json, generated_by, model, created_at |
| `audit` | `unix_ms/id` | device_id, action, node_id, session_id, detail |
| `settings` | `report` | 日报模板、额外消息、所选 node、模型 |

列表用前缀扫描（`node_id/`、`YYYY-MM-`），过期用时间戳 key 顺序删除；写操作在单写事务里串行，量级完全够。node 侧只有一个 `state.json`（原子写）和运行日志；无数据库。会话真相永远在 `~/.claude`。hub 每日做一次 KV 文件快照，保留 7 天。

**多用户预留**：V2 开多用户时，nodes / sessions / notifications / reports / audit / push_subs 的 key 再加 `owner_id/` 前缀；MVP 单用户先不引入租户字段，避免过度设计。

### 7.9 协议

- node ↔ hub：一条 WSS 长连接，JSON 控制帧 + 二进制终端帧；JSON-RPC 风格（`req` / `res` / `event`），流 id 多路复用；node 断线指数退避重连。
- 客户端 ↔ hub：REST 拉列表/历史，WS 订阅会话（状态事件 + 终端流）。
- 版本协商：`hello` 带 `protocol` 与 `claude_version`；不兼容时明确提示而不是静默错乱。
- 所有时间用 UTC 毫秒；展示按浏览器时区。

### 7.9.1 版本与升级

- 单一版本号来自 git tag，构建期 `-ldflags -X github.com/kanson1996/neutrino/internal/protocol.Version=...`；未打 tag 的本地构建为 `dev`，不静默覆盖。`Commit` 一并注入，`neu version` / `doctor` / hub `/healthz` 都带。
- 发版流水线：push `v*` tag → GitHub Actions 构建 `dist/neu-<os>-<arch>` + `checksums.txt` → Release。hub 的 `update` 包查 Releases API、做 semver 比较、下载并按 `checksums.txt` 校验 sha256、运行新二进制确认版本后原子替换（保留 `.old`）。
- hub 升级：PWA 触发后在后台下载替换，响应写完再 `syscall.Exec` 原地重启；进程内任务会中断，页面自动重连。
- node 升级：hub 从自身 `dist/` 或数据目录 `dist/` 提供目标平台二进制（复用 `/download/neu`），通过 `MethodUpgrade` 让 node 下载、校验、替换并 re-exec。同样保留 tmux 会话。
- 自动升级：node 在 `hello` 中带 `auto_update`；hub 命中新版本时推送 `update` 事件（按节点 10 分钟节流），node 后台完成升级。hub 启动 30 秒后后台检查，之后每 6 小时刷新，检测结果缓存 30 分钟，避免频繁打 GitHub API；`NEUTRINO_UPDATE_API` / `NEUTRINO_UPDATE_REPO` 可指向镜像，`NEUTRINO_DISABLE_UPDATE_CHECK=1` 关闭。
- 兼容：老 node 不认识 `upgrade` 方法会返回 unknown method，hub 显示错误而不影响其他功能。

### 7.10 技术栈

| 层 | 选型 | 理由 |
| --- | --- | --- |
| 后端 | Go 单二进制 | 静态链接、低内存、PTY/WS 生态成熟 |
| 关键库 | `creack/pty`、`coder/websocket`、`go.etcd.io/bbolt`、`webpush-go`、`x/crypto`（argon2/autocert） | 纯 Go、无 CGO；直接依赖 5 个；配置用标准库 JSON；不引入 SQL 引擎 |
| 前端 | 原生 JS + xterm.js + marked/DOMPurify + esbuild | 无 UI 框架；xterm 按需加载；产物 embed |
| 样式 | 原生 CSS + 设计 token | 不引 UI 库，不引 CDN 字体 |
| PWA | 手写 Service Worker + manifest | 安装到桌面、接收推送 |
| 部署 | systemd user + `loginctl enable-linger`（Linux），launchd（macOS），内置 autocert（默认） | 单二进制；退出 SSH 后 node 仍在线；已有反代时 Caddy/Nginx 可选 |
| 测试 | `fake-claude` 桩、黄金 JSONL、Playwright、Docker 集成 | 不依赖真实模型也能回归 |

依赖口径：**运行时零外部依赖**；构建期需要 Go 工具链和 Node（只用于打包前端，产物 embed 进二进制）。`CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` 产出静态单文件，覆盖 linux/amd64、linux/arm64、darwin/arm64。前端资源全部 embed；运行时唯一的第三方请求是**可关闭**的 GitHub Releases 更新检查（`NEUTRINO_DISABLE_UPDATE_CHECK=1` 关闭），以及升级时显式下载二进制。

#### 7.10.1 为什么是 Go，而不是 Rust

单看常驻内存和编译期并发安全，Rust 更好。这个产品仍默认 Go，因为瓶颈不是 CPU/内存，而是 3 周内把 PTY、WebSocket、认证、hooks、transcript 解析稳稳拼起来。

| 维度 | Go | Rust |
| --- | --- | --- |
| 运行时依赖 | 纯 Go 可做静态单文件，无 CGO | musl 静态单文件，无 GC |
| 第三方依赖 | 标准库覆盖 HTTP/TLS/JSON/crypto/embed，直接依赖 5 个 | tokio/axum/hyper/rustls/serde 等，直接与传递依赖更多 |
| 资源足迹 | 二进制 15–22 MB，RSS 20–40 MB | 二进制 8–15 MB，RSS 8–20 MB |
| 安全 | 内存安全；数据竞争靠 race detector | 内存安全 + 编译期消除数据竞争 |
| 开发与交付 | 编译快、交叉编译一条命令、goroutine 适合流转发 | 编译慢、async 生命周期复杂、交叉编译配置更多 |
| 生态匹配 | `creack/pty`、`coder/websocket`、`webpush-go` 成熟直接 | `portable-pty`、axum WS、rustls 可用，Web Push 相关 crate 需评估 |
| 3 周 MVP | 可行 | 预计 +1–2 周 |

**结论：默认 Go；如果“最小内存 + 编译期并发安全”优先于“3 周交付 + 易维护”，切 Rust 是合理的，产品与架构不变。** Rust 等价栈：tokio + axum + rustls + portable-pty + redb + serde + rust-embed。

轻量与安全的大头由架构决定，不是语言：单二进制、无 Docker / DB 服务 / Node 运行时、node 只出站、按需读 transcript、非 root、systemd 沙箱。Go 与 Rust 的差异大约是 10–20 MB RSS、5–10 MB 二进制——在一台本来就在跑 Claude Code 的服务器上，这不是决定性差距。

### 7.11 轻量预算

| 指标 | 目标 |
| --- | --- |
| 二进制 | < 25 MB（含前端） |
| node 常驻内存 | 空闲 < 30 MB；4 个终端 < 80 MB |
| hub 常驻内存 | 4 节点 < 60 MB |
| 首屏 JS | < 200 KB gzip（xterm 另按需加载） |
| 接入耗时 | 单机 < 60 秒，4 台 < 5 分钟 |
| attach 延迟 | 同区域 P95 < 300 ms |
| 推送延迟 | P95 < 5 秒 |
| hub 磁盘 | 仅 KV 元数据，月增 < 50 MB |

### 7.12 故障与逃生

| 故障 | 影响 | 兜底 |
| --- | --- | --- |
| hub 挂 | 手机无法控制 | 会话不受影响；SSH + tmux 照常 |
| node 挂 | hub 显示离线 | tmux 与 claude 继续跑；重启 node 自动收养 tmux 会话 |
| 网络抖动 | 终端断流 | 自动重连 + capture-pane 快照 |
| 服务器重启 | tmux 消失 | 历史仍在，一键 `--resume`；可选恢复上次 N 个 |
| Claude 升级改 transcript | 对话渲染异常 | 解析容错 + 未知类型忽略；终端永远可用 |
| 审批解析失效 | 按钮不准 | 自动回退原始屏幕 + 数字键 |
| KV 文件损坏 | 元数据丢失 | 从各 node 重新同步；会话零丢失 |

---

## 8. 安全设计

**先接受一个事实：把 hub 暴露到公网，等价于把 SSH 暴露到公网。** 因此安全不是附加项，是上线门槛。

| 面 | 措施 |
| --- | --- |
| 登录 | 首次生成管理员密码（Argon2id）；30 天签名会话；passkey/TOTP/设备吊销列入 V1 |
| 节点身份 | 每节点 256-bit token，仅显示一次，hub 存哈希；可轮换；token 只能操作自己的节点；接入码 10 分钟有效、一次性 |
| 传输 | 只走 HTTPS/WSS，TLS 1.2+，HSTS；内置 autocert 自动证书（已有反代则交给 Caddy/Nginx） |
| Web | 严格 CSP，不加载第三方 JS；Markdown/工具输出经 DOMPurify 清洗；cookie HttpOnly + Secure + SameSite=Lax；写操作校验 CSRF token；WS 校验 Origin |
| 滥用 | 登录限速与锁定；REST 限流；请求体上限；审计 90 天 |
| 执行边界 | node 以你的用户身份运行（非 root）；cwd 限制在配置的根目录；启动参数 argv 化；输入走 tmux buffer，不拼 shell |
| 宿主 | systemd 沙箱：`NoNewPrivileges`、`PrivateTmp`、`ProtectSystem`、`RestrictAddressFamilies`；只放开 `~/.claude`、项目根和 tmux socket |
| 权限 | **绝不自动批准**；`bypassPermissions` 创建会话时红色警告 + 二次确认 |
| 部署选择 | A：公网域名 + 内置 autocert（推荐，随处可用）；B：仅 Tailscale 内网（不暴露公网）；C：已有 Caddy/Nginx 时关闭内置 TLS |
| 应急 | 一键吊销所有设备、轮换节点 token、停止全部会话；审计定位操作 |

恢复预案：hub 被入侵时，node 的 token 与 tmux 会话是最后防线；文档提供“断网、吊销、逐个重建”的 10 分钟清单。

多用户模式下，管理员默认只管理账号、节点和审计，不默认读取会话内容；共享服务器必须**一人一个 Unix 账号、一人一个 node**。neutrino 不替代操作系统隔离，共用登录就谈不上会话隔离。

---

## 9. 里程碑

一个人的节奏（配合 Claude Code），每个阶段结束都能真实使用：

| 阶段 | 时间 | 范围 | 退出标准 |
| --- | --- | --- | --- |
| **M0 骨架** | 2 天 | 单二进制、hub/node 握手、登录、PWA 壳、WS 通道 | 手机能登录并看到节点上线 |
| **M1 遥控器** | 5 天 | 节点接入、会话发现/新建/恢复、tmux、PTY 终端、快捷键盘 | 一整天不手动 SSH 也能干活 |
| **M2 感知** | 5 天 | 对话流、状态机、hooks、Web Push/Bark、收件箱、审批卡片 | 离开电脑也能及时处理审批 |
| **M3 闭环** | 5 天 | 日报、安装脚本、审计、安全加固、文档、连续 dogfood | 一周日常全部迁移，日报 < 2 分钟 |

**上线验收清单**

- [ ] 4 台机器一键接入，重启后自动上线。
- [ ] 新建会话可在原生 `claude --resume` 中看到并继续。
- [ ] hub / node / 网络分别被杀，会话都不丢；SSH 逃生路径演练通过。
- [ ] 手机审批一次真实权限请求，状态正确回到运行中。
- [ ] 推送在锁屏与 PWA 内都可达；免打扰生效。
- [ ] 日报能只靠事实生成，且 AI 润色不引入新事实。
- [ ] 未登录、错误 token、跨节点越权、路径穿越、XSS 注入测试全部通过。
- [ ] node 空闲内存 < 30 MB，二进制 < 25 MB。

---

## 10. 风险与对策

| 风险 | 概率 | 影响 | 对策 |
| --- | --- | --- | --- |
| 公网 hub 被攻击 | 中 | 高 | 强密码 + 限速 + 审计；默认内置 autocert；可切 Tailscale-only 或放在已有反代后 |
| 手机终端体验差 | 高 | 中 | 对话优先、终端兜底；快捷键盘；字号与横屏优化 |
| 审批选项解析随版本失效 | 高 | 中 | 版本适配 + 快照测试；失败即回退终端，不猜 |
| transcript 格式变化 | 中 | 中 | 只依赖稳定字段；未知类型忽略；`fake-claude` 黄金样例 |
| iOS PWA 推送限制 | 中 | 中 | 引导“添加到主屏幕”；提供 Bark 通道 |
| 任务被误杀 | 低 | 高 | 停止会话二次确认；默认只杀 tmux 保留 transcript |
| hub 单点 | 中 | 中 | systemd 自愈 + KV 快照；会话不受影响；V2 再做双 hub |
| 日报事实抽取噪音大 | 中 | 低 | 先给事实清单再润色；按项目/会话可手工勾选 |
| 范围膨胀成又一个全功能客户端 | 中 | 高 | 守住“不做 IDE / 不做同步 / 不做多用户”；每个里程碑可独立使用 |
| 依赖新 CLI 特性 | 中 | 中 | 只用已确认的 `--session-id` / `--resume` / hooks；`neu doctor` 检查版本 |

---

## 11. 后续演进（非 MVP）

1. **原生后台会话优先**：当 `claude --bg` / `agents` / `attach` 稳定后，作为默认运行时，状态直接复用，代码更少。
2. **多模态入口**：手机拍照/上传图片 → 存到远端 cwd → 插入提示词；适合合规评测素材。
3. **产物预览**：会话中生成的图片/视频/报告直接预览，避免再开文件管理器。
4. **只读分享**：把一条会话或一份日报生成限时只读链接，给老板看进度。
5. **通知通道扩展**：企业微信、飞书、Telegram。
6. **小团队版（V2）**：一个共享 hub + 每用户独立空间；邀请制、本地账号/TOTP、`owner_id` 隔离、管理员只做账号/节点/审计/离职回收（默认不读会话内容）。预估 +3–4 周；SSO、会话共享、团队日报再加 2–4 周。若只是各自独立使用，优先每人一套实例，零代码改动。
7. **Hub 高可用**：双实例 + KV 复制，或把 hub 缩到只做信令。
8. **模板化派活**：把常用提示词 + 机器 + 目录存成模板，一键派发多条会话（仍不碰 Agent 运行时）。

> 多用户的前置条件：共享服务器上必须一人一个 Unix 账号、一人一个 node；不允许共用登录。否则 neutrino 无法做到会话隔离。

---

## 附录 A：CLI 与接口

```
neu hub init                 初始化 hub，输出地址与一次性的管理员密码
neu hub serve                启动 hub
neu node join --hub URL --code CODE
neu node serve               启动节点
neu status                   本机会话列表（终端里的极简视图）
neu attach <id>              本机直接 tmux attach
neu hooks install|uninstall  安装/卸载 Claude Code hooks（带备份）
neu doctor                   检查 tmux、claude 版本、hooks、连通性
neu upgrade                  替换二进制并重启服务
```

主要 REST / WS：

```
GET  /api/nodes
GET  /api/nodes/:node/sessions?cwd=
GET  /api/sessions/:node/:id/messages?before=
POST /api/sessions                  {node, cwd, title?, model?, permission_mode?, prompt?}
POST /api/sessions/:node/:id/input  {text} | {key}
POST /api/sessions/:node/:id/resume
POST /api/sessions/:node/:id/stop
POST /api/nodes/:node/digest        {from, to}
WS   /ws/client?node=:node&session=:id  （状态 + 终端）
WS   /ws/node                       （node 主动连）
POST /api/push/subscribe
GET  /api/inbox
```

## 附录 B：默认决策（可调）

| 决策 | 默认 | 备选 |
| --- | --- | --- |
| 后端 | Go 单二进制 | Rust（tokio/axum/rustls/portable-pty/redb，更小内存，开发更慢） |
| 前端 | 原生 JS + xterm.js | Preact / Svelte |
| 存储 | bbolt（纯 Go KV，无 CGO） | SQLite（需要 SQL 时）/ 其他 KV |
| 新建会话运行时 | tmux + 原生 claude | `claude --bg`（更原生，待验证稳定） |
| 暴露方式 | 公网域名 + 内置 autocert | Caddy / 仅 Tailscale / WireGuard 内网 |
| 推送 | Web Push + Bark | 企业微信 / 飞书 / Telegram |
| 账号 | 单用户 + 多设备 | 小团队多用户（V2） |
| 部署位置 | cloud-01（与其他服务器同区域） | 任意有公网出口的机器 |

---

## 附录 C：2 人小团队部署（零代码）

**适用**：2 名实习生、各自使用独立的服务器/Unix 账号、不需要集中审计或团队日报。

**推荐拓扑**：一台常开服务器上跑两个**独立的 hub 实例**（不是多用户 hub），Caddy 用两个子域分流；或每人自己的云服务器各跑一个 hub。每个 hub 有独立的数据目录、端口、管理员密码、VAPID 密钥；每台机器上每个 Unix 用户各跑一个 node。

```
alice.neu.example.com ── Caddy ── 127.0.0.1:8787   hub@alice（数据独立）
bob.neu.example.com   ── Caddy ── 127.0.0.1:8788   hub@bob  （数据独立）

alice 的 laptop / cloud-01 / cloud-02 ── node ──▶ alice hub
bob 的 laptop / cloud-03 / gpu-3090   ── node ──▶ bob hub
```

**步骤**

1. 建两个 Unix 账号；安装同一个 `neu` 二进制；用 systemd 模板 `neu-hub@<user>.service` 启动。
2. 各自 `neu hub init --listen 127.0.0.1:<port>`，设置自己的管理员密码；Caddy 配子域 + 自动 TLS，hub 只监听本机。
3. 每人在自己的机器上执行各自 hub 的 `install.sh --code ...`；node 以本人用户运行（systemd user + linger）。
4. 手机安装各自的 PWA、打开通知；每人只看到自己的机器和会话。
5. 升级时替换二进制并重启两个实例；备份两个数据目录。

**隔离与运维**

- 进程以各自 Unix 用户运行，数据目录/端口/token/VAPID 独立，互不可见。
- 推荐放在 Tailscale / 公司 VPN 后；若公网，必须 HTTPS + 强密码 + TOTP（各自开启）。
- node 永远不以 root 运行；终端继承该用户的权限（包括 sudo），权限策略要先定。
- 不需要多用户代码；这就是“共享域名、独立实例”。

**离职清单**

- 停止并删除该用户的 hub 实例/数据（或按政策归档）；吊销其设备与 node token。
- 删除其机器上的 node 服务与 hooks；结束其 Unix 账号下的 tmux 会话。
- 吊销 Tailscale / SSO 设备；清理 PWA 推送订阅。
- transcript 仍在其机器账号下，按公司数据政策处理。

**工作量**：1–2 天（含 Caddy/子域、systemd、双人接入、离职清单），代码改动为 0。

---

**最小可行的一句话总结：四台机器、一个网页、三下点击；会话还是原来的会话，Claude 还是原来的 Claude。**
