# neutrino 用户手册

简体中文 | [English](USER_GUIDE.en.md)

> Claude Code 的遥控器。把 `ssh → tmux → cd → claude` 收进一个界面。

neutrino 让你在手机或电脑上继续服务器上正在跑的 Claude Code 会话：看进展、看终端、处理权限确认、收通知、生成跨机器日报。

它**不是**新的 Agent，也不接管 Claude Code 的工作方式。它只是把原生的 `claude` 会话和 `tmux` 终端安全地搬到你的屏幕上。任何时候你都可以 SSH 上去，用原来的 `tmux attach` / `claude --resume` 继续。

---

## 1. 开始之前

你需要：

- 一台常开的服务器放 hub（云服务器最合适）。
- 每台要被管理的机器装一个 node：
  - 3 台云服务器、家里的 3090 台式机、MacBook 都可以；
  - node 以你的普通用户运行，不需要 root；
  - 机器上需要有 `tmux` 和 Claude Code CLI。
- 一个域名（推荐）或 Tailscale / 公司 VPN。

一个 hub 默认只服务一个人。两个人各自使用自己的 hub 实例即可，不需要共享账号。

## 2. 安装 hub

在准备放 hub 的服务器上：

```bash
# 下载或拷贝 neu 二进制，然后：
./neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
./neu hub serve
```

终端会打印一个**管理员密码**。它只显示一次，请立刻存进密码管理器。

如果有域名并希望 hub 自己申请 HTTPS 证书：

```bash
sudo ./neu hub init --domain hub.example.com --public-url https://hub.example.com
sudo ./neu hub serve
```

这会占用 80/443 端口。若服务器上已有 Caddy/Nginx，更推荐：

```bash
./neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
```

然后让反代把 `https://hub.example.com` 转到 `127.0.0.1:8787`（需要支持 WebSocket）。

只在内网/Tailscale 使用时，可以把 `--listen` 绑到内网地址，不需要公网域名。

## 3. 第一次登录与接入机器

1. 浏览器打开 hub 地址，输入管理员密码。
2. 点右上角「我的」→「接入机器」，得到一条安装命令和一个 8 位接入码。
3. 在目标机器上执行：

   ```bash
   curl -fsSL https://hub.example.com/install.sh | sh -s -- --code ABCD2345
   ```

   或者手动：

   ```bash
   ./neu node join --hub https://hub.example.com --code ABCD2345 --name cloud-01
   ./neu hooks install
   ./neu node serve
   ```

4. 回到网页，机器会出现在列表里，通常 10 秒内上线。

安装脚本会：

- 把 `neu` 放到 `~/.local/bin/neu`；
- 写入 `~/.config/neutrino/node.json`；
- 安装 Claude Code hooks（让等待确认/完成能通知你）；
- Linux 上创建并启动 `systemd --user` 服务；
- macOS 上提示你手动运行 `neu node serve`。

> 接入码 10 分钟内有效，只能用一次。

### 允许哪些目录

默认只允许 `$HOME` 下的项目目录。如果项目在 `/opt`、`/data` 等位置，用 `--roots` 显式放开：

```bash
./neu node join ... --roots /home/you/work,/data/projects
```

### 同一台服务器上有多个人

必须一人一个 Unix 账号、一人一个 node。各自在自己的账号下执行 `node join`、`hooks install` 和 `node serve`。node 默认用数据目录下的 Unix socket 接收 hooks，不会争抢端口。不要共用服务器登录账号。

## 4. 日常使用

### 继续昨天的会话

打开 PWA，首页第一块是「继续」：最近用过的会话，跨机器混排。点进去：

- 如果 tmux 里的会话还活着，直接接管终端；
- 如果已经结束，点「继续」会用 `claude --resume <uuid>` 恢复。

### 新建会话

1. 首页「＋ 新建」或机器页「＋ 新建」。
2. 选机器、填项目目录、可选首条提示词、模型、权限模式。
3. 启动后进入会话页。

权限模式默认跟随该机器的 Claude Code 配置。**“跳过权限（危险）”** 会允许 Claude 直接执行命令，只建议在隔离环境使用。

### 看进展

会话页上半部分是对话：

- 助手文本按 Markdown 渲染；
- 工具调用折叠成卡片，点开看参数；
- 思考过程默认折叠；
- 页面每 2 秒刷新一次。

右上角「终端」切到完整的 tmux 终端。手机上终端下方有一排快捷键：Esc、Tab、方向键、Enter、Ctrl-C、数字键、y/n。

### 处理权限确认

Claude 需要确认时：

1. 首页/通知会出现「需要你的确认」；
2. 点开会话，会出现选项按钮（例如“允许一次 / 总是允许 / 拒绝”）；
3. 点一个选项，按键会发到原始终端；
4. 如果 neutrino 解析不了选项，只会显示终端屏幕和数字键，不会猜。

**neutrino 永远不会自动批准。** 所有选择都由你做出。

### 停止会话

右上角「停止」会结束 tmux 会话，transcript 保留，之后可以点「继续」恢复。停止前会二次确认。

### 找不到历史会话？

neutrino 会扫描 `~/.claude/projects/**/*.jsonl`。只要会话是原生 Claude Code 创建的，就会出现在「会话」列表里（可能显示为“已结束”）。不是 neutrino 启动、也不在 tmux 里的交互式会话只能读取和收通知，不能远程接管。

## 5. 通知

在「我的 → 推送通知」启用。

- **iPhone / iPad**：iOS 16.4+，需要先把网页「添加到主屏幕」，再从主屏幕打开后启用通知。
- **Android / 桌面**：Chrome / Edge / Safari 通常直接可用。
- 通知正文默认是固定状态文案（机器和会话标题仍会显示），不发送 Claude 回复或代码。需要把最后一段 Claude 总结/hook 消息作为正文时，在 `node.json` 设置 `"notify_include_summary": true`；正文会经过浏览器推送服务（以及配置的 Bark 服务器）。
- 也支持 Bark：在 hub 配置 `hub.json` 中设置 `bark_url`，重启 hub 即可。

## 6. 日报

「日报」页：

1. 展开「生成设置」：
   - **用哪台机器上的 Claude Code**：选一台在线机器，或选「不调用 Claude」只生成事实草稿；
   - **模型**：跟随机器配置，或指定 sonnet / opus / haiku；
   - **日报模板**：Markdown 模板，支持 `{{date}}` 占位符，例如标题层级、分节、语气；
   - **额外消息 / 要求**：例如「按项目归类，突出风险和明天计划」。
   设置会保存在 hub 上，下次自动带出，也可以点「保存设置」立即保存。
2. 选择日期（默认今天），点「生成」。
3. 等待 30–90 秒：hub 先向每台机器收集当天事实，再把模板 + 要求 + 事实交给所选机器的 Claude Code 成稿。
4. 得到 Markdown 日报，可编辑、复制、下载。

生成草稿时只喂事实清单，并要求模型不得新增事实；Claude 以无工具、无 hooks、不写会话记录的方式运行，不会出现在会话列表，也不会触发通知。选择「不调用 Claude」时完全不使用大模型，只输出按机器/项目整理的事实草稿。定时生成在后续版本提供。

## 7. 两台机器/两个人的推荐部署

- 一个人用：hub 放自己的一台常开云服务器，node 装在所有机器上。
- 两个实习生各自用：
  - 各建一个 Unix 账号；
  - 在同一条常开服务器上跑两个独立 hub（不同端口/数据目录/子域），或各自把 hub 放自己的云服务器；
  - 各自安装自己的 node 和 PWA；
  - 互不可见，不需要多用户功能。
- 不需要集中审计时，离职就停掉其 hub、删除 node 服务、吊销设备和 token。

## 8. 安全建议

- 公网 hub 等于公网 SSH 入口：使用 HTTPS、强密码，最好放在 Tailscale / 公司 VPN 后。
- node 以你的 Unix 用户运行；终端继承该用户的权限，包括 sudo。请收紧生产权限。
- 不要把 hub 密码发给别人；每个人用自己的实例。
- 定期备份 hub 的数据目录（`~/.local/share/neutrino/`）。
- 不用时可以在「我的」退出登录，或直接停掉 hub。
- 怀疑密码泄露时运行 `neu hub passwd`：它会更新密码并轮换 cookie secret；重启 hub 后所有设备上的旧登录都会失效。

## 9. 常见问题

**Q：机器离线了，任务还在跑吗？**
在。tmux 和 Claude 不受 hub/node 影响。恢复网络后 node 会自动重连；也可以直接 SSH 上去 `tmux attach`。

**Q：hub 挂了怎么办？**
所有会话不受影响。SSH 到机器上继续用 `tmux attach` 或 `claude --resume`。修好 hub 后 node 会自动重连。

**Q：为什么会话状态是“已结束”但 transcript 还在？**
tmux 会话结束了，历史记录还在。点「继续」即可恢复。

**Q：终端里中文/颜色不正常？**
neutrino 使用 xterm.js 和 `TERM=xterm-256color`。如果程序依赖特定终端能力，可以直接 SSH 用原生终端。

**Q：通知收不到？**
检查：浏览器通知权限、PWA 是否安装（iOS）、hub 的 VAPID 密钥是否存在、Claude Code hooks 是否安装（`neu doctor`）、hub 是否能访问推送服务。Bark 用户检查 `bark_url`。

**Q：`neu doctor` 报 hooks 未安装？**
执行 `./neu hooks install`，它会合并到 `~/.claude/settings.json`，并备份原文件。

**Q：安装脚本下载的是 hub 所在平台的二进制？**
默认是。需要给其他架构安装时，在 hub 上执行 `make dist`，把对应文件放到 hub 可执行文件旁的 `dist/` 目录，或用 `--claude-bin` / 手动拷贝二进制。

**Q：能不能多人共享一个 hub？**
当前版本不做多用户。每个人一套实例更安全、更简单；等以后确有统一审计需求再做团队版。

**Q：数据存在哪里？**
- 会话 transcript：各机器的 `~/.claude/projects/`；
- hub 元数据/通知/日报：hub 数据目录的 bbolt 文件；
- 不向第三方同步代码或 transcript。

## 10. 状态说明

| 状态 | 含义 |
| --- | --- |
| 运行中 | tmux 活着，Claude 正在工作 |
| 等你确认 | Claude 需要权限/输入 |
| 空闲 | 本轮结束，等待你下一步 |
| 已结束 | tmux 已退出，可恢复 |
| 异常 | 进程非 0 退出或出现错误 |
| 离线 | node 不在线，最后状态未知 |
| 未知 | 节点在线，但暂时取不到会话状态 |

## 11. 快捷键

- 会话输入框：`Enter` 发送，`Shift+Enter` 换行。
- 原始终端：完整键盘可用；手机用下方快捷键盘。
- 浏览器：`Cmd/Ctrl + K` 暂未实现；请用「会话」页查看全部。

## 12. 升级与发版

- **检查新版本**：hub 每 6 小时后台检查一次，也可以在 PWA「我的 → 版本与升级」手动刷新，或运行 `neu update --check`。
- **升级 hub**：PWA 里点「升级并重启」，hub 会下载新版本、校验、原地替换并自动重启；也可以 `neu update` 后手动重启服务。
- **升级 node**：在「版本与升级」里点对应机器的「升级」，node 从 hub 下载对应平台的二进制并自动重启，tmux 里的会话不受影响。
- **自动升级**：接入 node 时加 `--auto-update`（或 `node.json` 里 `"auto_update": true`）。hub 检测到新版后会在 node 上线时自动推送并升级；hub 自身不会静默替换 dev 构建。
- **离线环境**：设 `NEUTRINO_DISABLE_UPDATE_CHECK=1` 关闭远程检查，用 `make dist` 生成二进制后手动分发。
- **私有 fork / 镜像**：更新检查/下载需要 `NEUTRINO_GITHUB_TOKEN`（Contents: Read），给运行 `neu update` 的 shell 和 hub 服务设置即可；官方仓库已公开，默认无需 token；node 从 hub 下载，也不需要 token。

发版：`git tag v0.2.0 && git push origin v0.2.0`，GitHub Actions 会构建全平台二进制并创建 Release。

## 13. 版本与限制

当前为 MVP：

- 单用户；
- 对话 2 秒轮询刷新；
- 不提供代码编辑、文件树、diff、图片/视频预览；
- 日报无定时生成；
- 自动升级依赖 GitHub Release 与 hub 内置的对应平台二进制，hub 本身升级后会自动重启（进程内 re-exec）；
- 不接管 `claude agents` 的后台会话；
- 无结构化审计和设备管理页；
- Windows node 未支持。

这些都在路线图里；核心原则不变：**原生会话、数据不搬家、随时可退回命令行**。
