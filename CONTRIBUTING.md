# 参与贡献

简体中文 | [English](CONTRIBUTING.en.md)

感谢你愿意帮 neutrino 变得更好。这是一个自托管的单用户工具，改动尽量小而聚焦；动手前请先开 issue 说明动机（typo、文档修正可以直接开 PR）。

## 开发环境

- **Go 1.26.12+**：以 `go.mod` 里声明的版本为准。
- **Node 22+**：只在构建前端（esbuild + `web/src`）时需要。
- **tmux**：会话和终端都跑在 tmux 里，集成测试与 `make smoke` 依赖它。
- **Claude Code CLI**：`claude` 需要在 `PATH` 里；自动化测试使用 fake claude，不消耗模型额度。

前端依赖用 `npm ci` 安装，`make build` / `make web` 会自动执行。

## 构建与测试

完整命令和说明见 README 的 [测试](README.zh-CN.md#测试) 与 [快速开始（本机）](README.zh-CN.md#快速开始本机) 两节，这里只列入口：

- `make build`：前端 + 本机二进制；
- `make test` / `make test-race` / `make vet`：单元测试、带 race 的测试（含 tmux 集成测试）、静态检查；
- `make smoke`：端到端冒烟，需要 `curl`、`tmux`、`python3`；
- `npm run build`：只验证前端构建。

提 PR 前，本地至少跑一遍与 CI 等价的检查：

```bash
npm ci && npm run build
go vet ./...
go test ./...
```

> `make test-race` 和 `make smoke` 更慢；涉及会话、tmux、hooks、日报的改动请补跑。
>
> `internal/web/dist/` 是提交进仓库的前端构建产物（embed 进二进制）；改了 `web/src/` 请跑 `npm run build` 并一并提交更新后的产物，保证只跑 `go build` 也是最新前端。

## 分支与 commit

- 从 `main` 拉分支，分支名用 `feat/<topic>` / `fix/<topic>` / `docs/<topic>`。
- commit 信息遵循 [Conventional Commits](https://www.conventionalcommits.org/zh-hans/v1.0.0/)：`feat:`、`fix:`、`docs:`（也接受 `refactor:` / `test:` / `chore:`），与仓库现有历史一致。
- 主题行用英文、祈使语气、保持一行；需要解释背景时在正文写「为什么」，参考已有 commit。
- 一个 PR 尽量只做一件事，避免混入无关的格式化或重构。

## PR 流程

1. fork 仓库，从 `main` 拉分支；
2. 完成改动，跑上面「与 CI 等价」的检查；
3. 提 PR，描述里写清楚：
   - **动机**：要解决什么问题；
   - **行为变化**：用户可见的变化，没有就写「no behavior change」；
   - **测试方式**：跑了哪些命令、覆盖了什么、在哪个平台测的；
4. `.github/workflows/ci.yml` 必须变绿；review 意见在同一分支追加 commit，不要强推覆盖已 review 的历史；
5. 合并由维护者完成（squash），请不要在 PR 里自己 merge。

## 不要提交

- 构建产物：`dist/`、`bin/`、`node_modules/` 等（已在 `.gitignore`，提交前看一眼 `git status`）；
- 任何 secret：token、密码、VAPID 私钥、`hub.json` / `node.json`、Claude 的 transcript 或日志；
- 与改动无关的大规模格式化。

## 平台说明

- **Windows node 暂不支持**；hub / node 目前只验证 Linux 和 macOS（含 Apple Silicon）。
- 跨平台改动（路径、进程、signal、PTY、tmux、文件权限）请在 PR 里写明**实际测试的平台和架构**，只测过一个平台也要说明。
- 涉及发版、升级、`make dist` 的改动，请确认 `neu version` 输出和交叉编译产物仍然正确。

## 安全相关

漏洞请不要开 public issue，按 [SECURITY.md](SECURITY.md) 私密报告。涉及认证、token、目录白名单、自动批准等高风险区域的 PR，请额外说明威胁模型。
