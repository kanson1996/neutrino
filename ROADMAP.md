# neutrino 路线图

简体中文 | [English](ROADMAP.en.md)

> 这份路线图按「用户价值 × 传播力 ÷ 实现成本」排序，不是承诺的交付日期；顺序会随 issue、Discussions 和真实使用反馈调整。

## 优先级说明

- **P0**：下一个版本，直接影响「能不能装上、看懂、用起来」。
- **P1**：之后 1–2 个版本，决定日常使用是否顺手。
- **P2**：有明确需求再做，主要提升协作与传播。
- **P3 / V2**：规模化与生态，成本高，先收集需求。

## P0 · 降低试用门槛（v0.2.x）

| 功能 | 说明 | 状态 |
| --- | --- | --- |
| 中英文双语文档 | README、用户手册、贡献/安全/变更记录提供英文版，顶部可切换 | 进行中 |
| 首屏截图与演示 | README 顶部 3 张截图 + 90 秒 GIF；仓库 Social preview | 待做 |
| Docker 一键部署 | Dockerfile + compose（hub + 可选 Caddy 自动 HTTPS），保留二进制和 systemd 方式 | 待做 |
| v0.2.0 发版 | 模块路径规范化后的首个版本，`go install` 生效，写清升级说明 | 待做 |

## P1 · 日常使用效率（v0.3.x）

| 功能 | 说明 |
| --- | --- |
| 英文界面 | PWA 文案抽成语言资源，按浏览器语言切换，`?lang=en` 可覆盖 |
| 会话搜索与筛选 | 按项目、节点、状态、关键词过滤；跨机器统一搜索 |
| Token / 费用看板 | 从 Claude Code transcript 的 usage 汇总每次会话、每天、每台机器的 token 与估算费用 |
| 定时日报 + AI 润色 | 每日 18:30 自动生成，`claude -p` 本地润色，保留历史版本（design.md 5.2） |
| 产物预览 | 会话里的图片、Markdown、diff 直接在 PWA 打开（design.md 11.3） |
| PWA 安装引导 + 手机扫码登录 | 手机添加到主屏幕；电脑端显示二维码，手机扫码登录 hub（design.md 5.2） |
| 纳管原生后台会话 | 读取 `claude agents --json`，用 `claude attach` 接管，不再只依赖 tmux（design.md 5.2） |

## P2 · 协作与传播（v0.4+）

| 功能 | 说明 |
| --- | --- |
| 只读分享链接 | 一条会话或一份日报生成限时只读链接，给同事或老板看进度（design.md 11.4） |
| 通知通道扩展 | Telegram、飞书、企业微信（design.md 11.5） |
| 设备与节点管理页 | 在线状态、版本、重命名、移除节点；从 CLI 搬到 UI |
| 模板化派活 | 常用提示词 + 机器 + 目录存成模板，一键派发多条会话（design.md 11.8） |
| 多模态入口 | 手机拍照或上传图片 → 存到远端 cwd → 插入提示词（design.md 11.2） |
| 结构化审计 | 谁在什么时候对哪个节点或会话做了什么操作，本地可查 |

## P3 · 生态与规模化（V2 评估）

- 小团队版：共享 hub + 每用户独立空间、邀请制、TOTP、`owner_id` 隔离（design.md 11.6；成本高，先收集需求）。
- Homebrew 与包管理器：`brew install`、apt 源、Scoop。
- Windows（WSL）节点。
- Hub 高可用：双实例 + KV 复制（design.md 11.7）。
- MCP server：把节点和会话能力暴露给其他 agent。

## 明确不做（V1 前）

- 代码编辑器、diff 查看、文件树。
- 代理模型 API、自动批准权限、自己调度 Agent。
- 云端备份、跨机器文件同步、会话内容上传第三方。
- 多租户 / RBAC（小团队版单列，V2 再评估）。

## 如何参与

- 想做什么，先在 [Discussions](https://github.com/kanson1996/neutrino/discussions) 或 issue 里说一声，避免重复劳动。
- 适合第一次贡献的任务会标 `good first issue`：文档校对、Dockerfile、截图脚本、Homebrew formula 都是好起点。
- 发布节奏：大约每 2 周一个 patch/minor；每个版本更新 [CHANGELOG.md](CHANGELOG.md)。
