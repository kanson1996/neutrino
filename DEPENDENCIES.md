# 依赖清单

neutrino 的运行时只有 **一个静态编译的 `neu` 二进制**。没有 Node、Python、JVM、Docker、数据库服务或外部 CDN 依赖。

- Go module：`neutrino`
- Go 版本：`go 1.26.12`
- 构建开关：`CGO_ENABLED=0`、`-trimpath -ldflags "-s -w"`
- 构建期前端：Node 22+ + npm（仅打包 PWA，产物 embed 进二进制）

## Go 直接依赖

版本锁定在 [go.mod](go.mod) / [go.sum](go.sum)。

| 模块 | 版本 | 用途 | 许可证 |
| --- | --- | --- | --- |
| `github.com/coder/websocket` | v1.8.15 | hub/node、hub/浏览器 WebSocket | ISC |
| `github.com/creack/pty` | v1.1.24 | `tmux attach` 的 PTY 终端流 | MIT |
| `go.etcd.io/bbolt` | v1.4.3 | hub 单文件 KV 元数据（无 CGO） | MIT |
| `github.com/SherClockHolmes/webpush-go` | v1.4.0 | Web Push + VAPID | MIT |
| `golang.org/x/crypto` | v0.60.0 | Argon2id、ACME autocert | BSD-3-Clause |

Go 的 HTTP、TLS、JSON、embed、crypto/rand 等均来自标准库，不额外引入 Web 框架。

## Go 传递依赖

| 模块 | 版本 | 来源 | 许可证 |
| --- | --- | --- | --- |
| `github.com/golang-jwt/jwt/v5` | v5.2.1 | webpush-go | MIT |
| `golang.org/x/net` | v0.64.0 | x/crypto | BSD-3-Clause |
| `golang.org/x/sys` | v0.50.0 | bbolt / pty / x/crypto | BSD-3-Clause |
| `golang.org/x/text` | v0.44.0 | x/net | BSD-3-Clause |

安全相关间接依赖：golang.org/x/net v0.64.0、golang.org/x/text v0.44.0（本次升级修复 govulncheck 报告的可达漏洞）。

为什么没有 SQLite：当前数据只是 4 台机器/单用户的元数据，bbolt 足够；同时避免 CGO 和大型驱动依赖。需要 SQL 查询时可在未来替换，存储层已收敛在 `internal/store`。

为什么没有 Web 框架：标准库 `net/http` + Go 1.22 路由模式足够，减少供应链和升级面。

## 前端依赖（构建期，运行时无外部请求）

版本锁定在 [package.json](package.json) / [package-lock.json](package-lock.json)。所有依赖都会被 esbuild 打包进 `internal/web/dist`，再由 Go embed 进二进制。

| 包 | 版本 | 用途 | 许可证 |
| --- | --- | --- | --- |
| `@xterm/xterm` | 5.5.0 | 终端渲染 | MIT |
| `@xterm/addon-fit` | 0.10.0 | 终端自适应尺寸 | MIT |
| `marked` | 15.0.12 | 助手 Markdown 渲染 | MIT |
| `dompurify` | 3.5.1 | Markdown / 工具输出 XSS 清洗 | MPL-2.0 OR Apache-2.0 |
| `esbuild` | 0.25.12 | 前端打包（仅开发依赖） | MIT |

前端使用原生 JS，没有 React/Vue/Preact 等 UI 框架。

## 系统依赖

| 依赖 | 要求 | 说明 |
| --- | --- | --- |
| Linux / macOS | Linux amd64/arm64、macOS arm64/amd64 | Windows 未测试 |
| `tmux` | 3.x（Linux 服务器通常预装） | macOS 可用 `brew install tmux` |
| Claude Code CLI | 支持 `--session-id`、`--resume`、hooks | `neu doctor` 会检查 |
| Go | 1.26.12+ | 仅构建期 |
| Node.js | 20+ | 仅构建前端 |
| 反向代理 | 可选 | 已有 Caddy/Nginx 时使用；也支持内置 autocert |

## 安装与升级

```bash
# 构建本机二进制
make build

# 交叉编译（供 hub 的 /download/neu 分发）
make dist

# 只更新前端产物
npm run build

# 更新 Go 依赖（谨慎，先看 go.mod diff）
go get -u ./...
go mod tidy
go test ./...

# 更新前端依赖
npm update
npm run build
go test ./...
```

依赖更新后请至少跑：

```bash
go test ./...
go test -race ./...
go vet ./...
npm run build
```

建议在 CI 中加入：

```bash
go install golang.org/x/vuln/cmd/govulncheck@latest
govulncheck ./...
# 前端/Go 的 SBOM 可按团队工具链补充
```

## 二进制/足迹

- 本机 arm64 构建约 8–9 MB（含 PWA 资源，`-s -w` 后）。
- 目标：node 空闲 RSS < 30 MB；hub 4 节点 < 60 MB。
- 没有运行时下载：`app.js`、`app.css`、xterm、Markdown、图标全部 embed。
- `node_modules/` 与 `bin/` 被 `.gitignore` 忽略；`internal/web/dist/` 需要提交，因为 `go:embed` 在编译期读取它。
