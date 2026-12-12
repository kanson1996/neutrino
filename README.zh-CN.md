# neutrino（中微子）

[English](README.md) | 简体中文

[![ci](https://github.com/kanson1996/neutrino/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/kanson1996/neutrino/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/kanson1996/neutrino?label=release)](https://github.com/kanson1996/neutrino/releases/latest)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> 把 `ssh → tmux → cd → claude` 收进一个界面。
> 不造新 Agent，只做原生 Claude Code 的遥控器。

neutrino 是一个自托管的单用户控制面：一台 hub 管理多台机器上的原生 Claude Code 会话。手机或电脑打开同一个 PWA，就能继续会话、看终端、处理权限确认、收通知、生成跨机器日报。

![neutrino：所有机器上的 Claude Code 会话，一处管理](docs/assets/home.png)

- **原生**：会话就是 Claude Code 自己的 session，在 neutrino 里创建的会话，SSH 到机器上 `claude --resume` 一定能看到。
- **零同步**：transcript、代码、产物都留在原机器，hub 只缓存元数据。
- **可逃逸**：底层是 tmux；hub 或 node 挂了，`ssh + tmux attach` 仍能继续干活。
- **单二进制**：一个 `neu` 同时是 hub、node 和 CLI；bbolt KV、通知、前端资源都嵌在里面。

想先知道「为什么做这个」，见 [background.md](background.md)。设计文档见 [design.md](design.md)，面向用户的使用说明见 [USER_GUIDE.md](USER_GUIDE.md)，依赖明细见 [DEPENDENCIES.md](DEPENDENCIES.md)。

## 在手机上接管

claude 马上要在工作站上执行 `git push`，你不在桌前。neutrino 把权限确认推到手机上：在手机上批准，看着同一个终端继续干活，结束后直接回话——一切都在会话真正运行的机器上完成。

![在手机上批准 Claude Code 的权限确认](docs/assets/takeover.gif)

| 跨机器的会话列表 | 会话详情 |
| --- | --- |
| ![跨机器的会话列表](docs/assets/sessions.png) | ![带权限确认的会话详情](docs/assets/session.png) |

## 为什么是 neutrino

neutrino 是自托管控制面，不是 Agent 工作台，也不是原生手机 App。它面向已经在多台机器上跑 Claude Code 的人：想在一个地方看到所有机器上的会话，又不想把 transcript 和代码搬出这些机器。

| | neutrino | [官方 Claude Code Remote Control](https://code.claude.com/docs/en/remote-control) | Agent 工作台与原生 App |
| --- | --- | --- | --- |
| 控制面 | 你自己的 hub 和 node | Anthropic 的 App 和本机 server | 厂商的 App、relay 或桌面端 |
| transcript 与代码 | 留在 node 上，hub 只存元数据 | 代码留在本机；连接期间 transcript 存在 Anthropic 服务器 | 在本机，或经 App 的 relay |
| 会话模型 | 原生 Claude Code，`claude --resume` 可用 | 原生本机会话 | 产品自己的运行时或包装层 |
| 多机 | 一个 hub 管多台 node | 每台机器一个 server，没有共享 hub | 因产品而异 |
| 控制面挂了 | `ssh + tmux attach` 仍能继续 | 远程访问结束；本机终端仍能继续 | 因产品而异 |
| 账号 / 遥测 | 无 | Claude 账号 + 付费计划（Pro/Max/Ultra/Team/Enterprise） | 通常需要账号或 relay |

**可能更适合别的工具，如果你**想要开箱即用、端到端加密的原生 iOS/Android App（[Happy](https://github.com/slopus/happy)），想要并行 agent、worktree、PR 的完整工作台（[Paseo](https://github.com/getpaseo/paseo)），想用 Telegram/邮件控制（[Claude-Code-Remote](https://github.com/JessyTsui/Claude-Code-Remote)），或者只需要从手机连一台本机会话（[官方 Remote Control](https://code.claude.com/docs/en/remote-control)）。

以上对比是 2026-12 的快照，不是结论；每个工具擅长的东西不同，neutrino 刻意保持小。

---

## 架构

```
手机 / 电脑（PWA）
        │ HTTPS + WSS
        ▼
hub（一台常开服务器）
  auth · 节点路由 · 通知 · 日报 · bbolt
        ▲
        │ node 主动出站 WSS（无需公网端口）
   ┌────┼──────────────┬──────────────┐
node cloud-01      node cloud-02   node gpu-3090 / laptop
   │                   │
tmux + 原生 claude    ...
~/.claude/projects/**/*.jsonl
```

- node 以你的 Unix 用户运行，不需要 root，也不开放入站端口。
- hub 不保存会话原文；transcript 永远在 node 上。
- 单用户设计；多个同事各自使用自己的 hub 实例即可，不需要多租户。

## 已实现（MVP）

- 单用户登录、一次性接入码、node token、Web Push / Bark 通知。
- 机器列表、在线状态、CPU/内存/磁盘/GPU/claude 版本概览。
- 扫描原生 transcript，列出历史会话；一键新建 / 恢复。
- 原生 `claude --session-id` + tmux 运行；终端 PTY 实时流；快捷按键。
- 聊天视图（Markdown、工具调用、思考折叠、轮询刷新）、原始终端切换。
- Claude Code hooks：等待确认 / 完成 / 会话开始结束；终端屏幕选项解析成按钮，永不自动批准。
- 跨机器日报：本地提取事实；可选用任意在线机器的 Claude Code，按自定义模板 + 消息成稿，可编辑、复制、下载。
- 安装脚本、systemd user service、`neu doctor`、内置 autocert（可选）。
- 版本管理：git tag 发版、`neu update`、PWA 内一键升级 hub / 任意 node、node 自动升级。

**尚未实现（见[路线图](ROADMAP.md)）**：定时日报、纳管 `claude agents` 后台会话、设备管理页、结构化审计、图片/视频产物预览、多用户/团队共享。

## 下载安装

不想自己编译的话，直接从 [Releases](https://github.com/kanson1996/neutrino/releases/latest) 下载预编译二进制：

| 平台 | 文件 |
| --- | --- |
| macOS（Apple Silicon） | `neu-darwin-arm64` |
| macOS（Intel） | `neu-darwin-amd64` |
| Linux（x86_64） | `neu-linux-amd64` |
| Linux（arm64） | `neu-linux-arm64` |

```bash
# 以 Apple Silicon Mac 为例；把文件名换成上表里你的平台
curl -fLO https://github.com/kanson1996/neutrino/releases/latest/download/neu-darwin-arm64
chmod +x neu-darwin-arm64

# 可选：用同一次 Release 的 checksums.txt 校验下载
curl -fLO https://github.com/kanson1996/neutrino/releases/latest/download/checksums.txt
sha256sum -c checksums.txt --ignore-missing   # macOS 用 shasum -a 256 -c checksums.txt --ignore-missing
```

下载到的就是一个 `neu` 可执行文件（hub、node、CLI 是同一个二进制）。可以 `mv neu-darwin-arm64 neu` 后放进 `PATH`，也可以直接用绝对路径调用。之后按 [快速开始（本机）](#快速开始本机) 里的 `hub init` / `hub serve` / `node join` 步骤操作；把 hub 部署到服务器见 [部署到服务器](#部署到服务器)，升级见 [发版与升级](#发版与升级)。

也可以用 Go 1.26.12+ 安装：

```bash
go install github.com/kanson1996/neutrino/cmd/neu@v0.2.0
```

> Windows 暂不支持：没有 Windows 预编译二进制，node 也只在 Linux / macOS 上验证过。

## 快速开始（本机）

依赖：Go 1.26.12+、Node 22+（仅构建前端）、tmux、Claude Code CLI。

> 想用容器运行 hub，见[方式 D：Docker Compose](#方式-ddocker-compose仅-hub)。

```bash
make build                  # npm ci + esbuild + go build -> bin/neu（仅本机架构）
./bin/neu hub init --listen 127.0.0.1:8787 --password 'change-me-now'
./bin/neu hub serve
```

> `make build` 产出的是**构建机自身平台**的二进制（例如 Apple Silicon Mac 上是 `darwin/arm64`）。
> 复制到 Linux 服务器运行会报 `cannot execute binary file: Exec format error`，请改用
> `make linux-amd64` / `make linux-arm64`（产物为 `bin/neu-linux-<arch>`），或 `make dist` 生成全平台二进制。
> 用 `./bin/neu version` 可以看到二进制平台，方便确认。

打开 <http://127.0.0.1:8787>，用刚才的密码登录；在「我的 → 接入机器」拿到接入码。本机或另一台机器执行（远程时把 `127.0.0.1` 换成 hub 地址）：

```bash
./bin/neu node join --hub http://127.0.0.1:8787 --code <CODE> --name my-node
./bin/neu hooks install --config ~/.config/neutrino/node.json
./bin/neu node serve
```

`install.sh` 会自动执行 join 和 hooks install。另一个终端里可以跑 `./bin/neu doctor` 检查 tmux、claude、hooks 和 hub 连通性。

> `node join` 默认允许 `$HOME` 下的目录；可用 `--roots /path/a,/path/b` 收紧。
> hook 默认走数据目录下的 Unix socket，不占端口；也支持 `--hook-listen 127.0.0.1:7788`。

## 部署到服务器

### 方式 A：hub 直接终结 TLS（内置 autocert）

需要有域名，并把 80/443 解析到 hub 服务器；进程需要绑定 80/443 的权限。

```bash
sudo ./bin/neu hub init --domain hub.example.com --listen 0.0.0.0:443 --public-url https://hub.example.com
sudo ./bin/neu hub serve
```

### 方式 B：放在 Caddy / Nginx 后面（推荐已有反代时）

```bash
./bin/neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
./bin/neu hub serve
```

反向代理把 `https://hub.example.com` 转到 `127.0.0.1:8787`，并支持 WebSocket。Caddy 示例：

```caddyfile
hub.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

hub 在反向代理后面时，把反代地址加进 `hub.json` 的 `trusted_proxies`（或 `hub init` 时传 `--trusted-proxies`），登录限流才能看到真实客户端 IP：

```json
"trusted_proxies": ["127.0.0.1/32"]
```

只有来自这些地址的 `X-Forwarded-For` 会被采信；客户端直连 hub 时保持为空。

### 方式 C：只在内网 / Tailscale

把 `--listen` 绑到内网地址或 `127.0.0.1`，用 Tailscale Serve / 公司 VPN 访问。Web Push 需要安全上下文；Tailscale 的 HTTPS 域名可用。

### 方式 D：Docker Compose（仅 hub）

```bash
NEUTRINO_ADMIN_PASSWORD='change-me-now' \
NEUTRINO_PUBLIC_URL='https://hub.example.com' \
docker compose up -d
```

镜像只运行 hub。node 不放进容器：它需要宿主机的 tmux、Claude Code CLI 和 `$HOME`，所以在每台 node 机器上安装 `neu` 二进制并运行 `neu node serve`。

`NEUTRINO_ADMIN_PASSWORD`（至少 8 位）只在首次启动、`/data/config/hub.json` 不存在时使用；之后复用 `neutrino-data` 卷里的配置。容器内监听 `0.0.0.0:8787`，自动推导的 public URL 会是 `127.0.0.1`，其他设备访问不到，所以 `NEUTRINO_PUBLIC_URL` 必须填浏览器和 node 实际使用的地址。命名卷首次创建会继承镜像内 `/data` 的属主（uid 10001）；如果用 bind mount，需要先自行 `chown`。

TLS 有两种方式：设置 `NEUTRINO_PUBLIC_URL=https://你的域名`、改好 `docker/Caddyfile`，用 `docker compose --profile tls up -d` 启用可选的 Caddy 服务；或者把 hub 放在现有反向代理后面。

### 机器接入脚本

PWA 的「接入机器」会生成一行命令，例如：

```bash
curl -fsSL https://hub.example.com/install.sh | sh -s -- --code ABCD2345
```

脚本会下载当前平台的 `neu`、执行 `node join`、安装 Claude Code hooks，并在 Linux 上创建 systemd user service。macOS 会提示手动启动 `neu node serve`。

> `/download/neu` 默认提供 hub 自身的二进制。需要给其他架构发版时，先执行 `make dist`，把 `dist/neu-<os>-<arch>` 放到 hub 可执行文件旁边（`<bin>/dist/`）、hub 数据目录下的 `dist/`，或用 `NEUTRINO_DIST_DIR` 指定目录；否则 hub 会返回 404。
>
> 典型场景：hub 跑在 Linux 服务器，Mac 上执行接入命令时报 `404`（`downloading neutrino for darwin/arm64`）。
> 这时在 Mac 上构建 `make dist`，然后上传：
>
> ```bash
> make dist
> scp dist/neu-darwin-arm64 you@server:~/dist/   # 或 ~/.local/share/neutrino/dist/
> # 如果 dist 不在 hub 二进制旁，就指定环境变量后重启 hub：
> NEUTRINO_DIST_DIR=$HOME/dist neu hub serve
> ```
>
> 重新在 Mac 上执行同一条 `curl ... install.sh | sh -s -- --code ...` 即可。

> 如果目标机器报 `Exec format error`，说明复制过去的是别的平台（通常是 Mac）的二进制：用
> `make linux-amd64`（或 `make linux-arm64`）重新构建，把 `bin/neu-linux-<arch>` 传到服务器。
> `./bin/neu doctor` / `./bin/neu version` 会打印 `GOOS/GOARCH`。

## 发版与升级

### 版本号

版本在编译期通过 `-ldflags` 注入，来自 git tag：

- 正式版：`git tag v0.2.0 && git push origin v0.2.0`；
- 本地开发构建没有 tag 时为 `dev`（`neu version` 会同时显示 commit 和平台）。

`make build` / `make dist` 会自动读取当前 tag（也可 `make dist VERSION=v0.2.0`）。推送 `v*` tag 后，GitHub Actions（`.github/workflows/release.yml`）会构建 `dist/neu-<os>-<arch>`、生成 `checksums.txt` 并创建 Release。

### 检查与升级

```bash
neu update --check        # 只检查
neu update                # 下载并替换当前二进制（保留 <exe>.old）
neu update --repo owner/name   # 私有 fork / 镜像
```

`neu update --check` 和 hub 的更新检查会请求 GitHub Releases API。仓库已公开，默认不需要任何 token；`NEUTRINO_UPDATE_REPO` 可以指定仓库，`NEUTRINO_DISABLE_UPDATE_CHECK=1` 完全关闭更新检查。

只有在使用**私有 fork / 镜像**，或想避开 GitHub 对匿名请求的限流时，才需要设置 `NEUTRINO_GITHUB_TOKEN`（或 `GITHUB_TOKEN`），fine-grained token 只需该仓库的 **Contents: Read**。需要时给 `neu update` 和 hub 进程设置环境变量，例如 systemd：

```ini
[Service]
Environment=NEUTRINO_GITHUB_TOKEN=github_pat_xxx
```

node 升级不需要 token：它从 hub 的 `/download/neu` 下载。hub 启动 30 秒后会在后台检查一次，之后每 6 小时刷新；结果缓存 30 分钟，也可以随时手动刷新。替换后重启 hub / node 服务生效。

### PWA 里升级

「我的 → 版本与升级」：

- **hub**：显示当前/最新版本，点「检查更新」立即刷新；有新版本时可「升级并重启」（hub 下载、校验、原地替换后自动 re-exec，页面会自动重连）；
- **node**：按机器列出版本、是否落后、是否开启自动升级；点「升级」会让该 node 从 hub 的 `/download/neu?os=&arch=` 下载对应二进制、校验版本后自动重启。tmux 会话不受影响。

node 自动升级（hub 发现新版后主动推送）：接入时加 `--auto-update`，或编辑 `node.json` 设置 `"auto_update": true`。也支持安装脚本透传：

```bash
curl -fsSL https://hub.example.com/install.sh | sh -s -- --code CODE --auto-update
```

> node 升级依赖 hub 内置对应平台的二进制：在构建机执行 `make dist`，把 `dist/neu-<os>-<arch>` 放到 hub 二进制旁的 `dist/`、hub 数据目录的 `dist/`，或 `NEUTRINO_DIST_DIR` 指定目录。hub 自身升级走 GitHub Release（或 `NEUTRINO_UPDATE_API` 指向的镜像）。

## CLI

```
neu hub init [--listen ...] [--public-url ...] [--domain ...] [--trusted-proxies ...] [--password ...] [--force]
neu hub serve [--config ...]
neu hub passwd [--config ...]
neu node join --hub URL --code CODE [--name ...] [--roots ...] [--claude-dir ...]
neu node serve [--config ...]
neu hooks install|uninstall [--settings PATH] [--config PATH]
neu hook                    # Claude Code hooks 调用，不手动运行
neu status [--config ...]    # 本机会话列表
neu attach <session-id>      # 本机 tmux attach
neu doctor [--config ...]
neu version
```

配置默认位置（受 `NEUTRINO_CONFIG_DIR` / `NEUTRINO_DATA_DIR` 影响）：

- hub：`~/.config/neutrino/hub.json`，数据 `~/.local/share/neutrino/`
- node：`~/.config/neutrino/node.json`，数据 `~/.local/share/neutrino/`
- Claude：`~/.claude`（可用 `CLAUDE_CONFIG_DIR` 或 `--claude-dir` 覆盖）

hub 配置包含 Argon2id 管理员哈希、cookie secret、VAPID 密钥；node 配置包含 node token 和 hook token。文件权限 0600。

服务端与通知语言跟随 Web UI 中选择的语言（多设备以最近一次选择为准）。CLI 语言依次读取 `NEUTRINO_LANG`、`LC_ALL`/`LC_MESSAGES`/`LANG`，默认英文。

## 通知

- Web Push：在「我的 → 推送通知」启用；iOS 需 16.4+ 且把 PWA 添加到主屏幕。
- Bark：在 `hub.json` 里设置 `bark_url`（例如 `https://api.day.app/YOUR_KEY`）。
- 通知正文默认是固定状态文案，不包含 Claude 回复、代码或文件路径。如需把最后一次 Claude 总结（Stop）或 hook 消息（确认/等待）作为正文，在 `node.json` 设置 `"notify_include_summary": true`；此时正文会经过浏览器推送服务，以及配置的 Bark 服务器。
- 通知来源是 Claude Code hooks；即使你直接 SSH 跑 `claude`，只要 hooks 安装在该用户下，通知也会到达。
- 收到「等待确认」时，neutrino 会截取终端最后若干行解析编号选项；解析失败时只展示终端和数字键，不猜。

## 日报

「日报」页分两步：

1. **提取事实**：每台 node 从 transcript 中提取用户需求、Claude 总结、改动文件、关键命令、错误和 git 信息；
2. **成稿（可选）**：在「生成设置」里选择任意一台在线机器，使用它上面的 Claude Code 按你的 Markdown 模板和额外消息生成日报；不选机器则只输出事实草稿。

模板、额外消息、所用机器和模型会保存在 hub 上，下次打开自动带出。Claude 以 `claude -p --safe-mode --tools "" --no-session-persistence` 运行：不加载 CLAUDE.md/skills/hooks、不执行工具、不写入会话记录，因此不会出现在会话列表，也不会触发通知或污染第二天的日报。生成结果可编辑、复制、下载。定时生成尚未实现。

## 测试

```bash
make linux-amd64 # 交叉编译 Linux x86_64 -> bin/neu-linux-amd64
make linux-arm64 # 交叉编译 Linux arm64 -> bin/neu-linux-arm64
make dist        # 全平台二进制 -> dist/neu-<os>-<arch>
make test        # go test ./...
make test-race   # 需要 tmux 的集成测试也会跑
make vet
make smoke       # 端到端：hub + node + fake claude + 会话 + hooks + 日报
npm run build    # 验证前端构建
```

`make smoke` 需要 `curl`、`tmux`、`python3`，不会调用真实 Claude、不会消耗模型额度。

测试覆盖：

- Argon2id 密码、签名 cookie、token 与 UUID。
- transcript 解析（文本、思考、工具调用、工具结果、中文、标题）。
- bbolt 节点/会话/通知/日报/接入码/推送订阅。
- hooks 合并、幂等安装、卸载保留用户 hooks；事件到通知的映射。
- 真实 tmux + fake claude 的会话创建、prompt 发送、transcript 读取、停止。
- hub 登录、静态资源、接入码、node WebSocket、通知入库、安装脚本。
- 日报 Markdown 生成、权限选项解析。

没有真实 Claude 也能回归：测试使用 fake claude，不消耗模型额度。

## 目录

```
cmd/neu/                  CLI 入口（hub/node/hook/hooks/doctor...）
internal/
  auth/                   密码、cookie、token、UUID
  config/                 路径、配置、目录白名单
  store/                  bbolt 元数据
  transcript/             原生 JSONL 解析与扫描
  tmux/                   tmux 命令封装
  node/                   会话管理、PTY、hooks、日报提取、指标
  update/                版本比较、GitHub Release 检查、自升级
  hub/                    HTTP/WS、节点注册、通知、推送、日报、升级编排
  protocol/               共享 JSON 类型
  web/                    前端 embed
web/src/                  PWA 源码（原生 JS + xterm.js）
internal/web/dist/        构建产物（embed 进二进制）
scripts/                  构建与图标脚本
```

## 安全注意

- 公网 hub 等价于公网 SSH 入口。请使用 HTTPS、强密码、尽量放在 Tailscale / 公司 VPN 后。
- node 以你的 Unix 用户运行；终端继承该用户的全部权限（包括 sudo）。生产环境请收紧权限。
- 所有 Claude 权限确认都需要你手动选择；neutrino 不会自动批准。`bypassPermissions` 只应在隔离环境使用。
- Web Push 载荷经过浏览器推送服务。默认通知正文是固定状态文案，不发送 Claude 回复、代码或文件路径；如果开启 `notify_include_summary`，正文可能包含 Claude 的总结或 hook 消息，并会经过这些第三方服务（以及配置的 Bark 服务器）。通知标题仍会包含节点名和由 prompt 生成的会话标题。
- 共享服务器必须一人一个 Unix 账号、一人一个 node；共用登录就没有会话隔离。

## 已知限制

- 单用户；多用户/团队版未实现（每人一套实例即可）。
- 会话列表和历史来自原生 transcript；不是 neutrino 启动、也不在 tmux 里的交互式会话，只能读取和收通知，不能远程接管。
- 聊天刷新是 2 秒轮询，不是完整的事件推送；终端是实时 WebSocket。
- PWA 可以安装，但不是离线应用：界面需要 hub 在线。Service Worker 只处理推送通知，不缓存页面。
- 日报定时生成、`claude agents` 后台会话纳管尚未实现。
- 结构化审计、设备管理页、产物预览尚未实现。
- `install.sh` 默认下载 hub 当前平台二进制；跨架构请用 `make dist` 并提供对应文件。
- Windows node 未支持；Linux 和 macOS 可用。

## 文档

- [background.md](background.md)：为什么做 neutrino——从每天 `ssh → tmux → claude` 的真实场景说起。
- [design.md](design.md)：完整产品与技术设计。
- [USER_GUIDE.md](USER_GUIDE.md)：面向用户的操作手册。
- [DEPENDENCIES.md](DEPENDENCIES.md)：Go / 前端依赖清单与维护方式。
- [CONTRIBUTING.md](CONTRIBUTING.md)：开发环境、构建测试与 PR 流程。
- [SECURITY.md](SECURITY.md)：漏洞报告方式与威胁模型。
- [CHANGELOG.md](CHANGELOG.md)：版本变更记录。
- [ROADMAP.md](ROADMAP.md)：按优先级排列的后续功能。

## 反馈

- **问题、想法、使用场景**：到 [GitHub Discussions](https://github.com/kanson1996/neutrino/discussions)——Q&A 提用法问题，Ideas 提建议（用 👍 投票），Show and tell 晒你的部署。
- **可复现的 bug**：[开 issue](https://github.com/kanson1996/neutrino/issues/new/choose)，附上 `neu version`、`neu doctor`、操作系统，以及问题出在 hub 还是 node。
- **安全漏洞**：按 [SECURITY.md](SECURITY.md) 私密报告，不要开公开 issue。

neutrino 不收集遥测；反馈完全自愿，都在 GitHub 上进行。
