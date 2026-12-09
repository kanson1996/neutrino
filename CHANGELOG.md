# Changelog

简体中文 | [English](CHANGELOG.en.md)

本项目的重要改动都会记录在这里。

格式参考 [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/)，版本号遵循 [语义化版本（SemVer）](https://semver.org/lang/zh-CN/)。

**此后每次发版都在本文件追加一节**：新改动先写进 `[Unreleased]`，发版时改成对应版本号并补上日期与比较链接；已发布的版本不再改写。

## [Unreleased]

## [v0.1.1] - 2026-12-06

### 修复

- 私有仓库下 release 下载会 404：更新检查与二进制下载现在会带上 `NEUTRINO_GITHUB_TOKEN`（未设置时回退 `GITHUB_TOKEN`），并改用 GitHub API 的 asset 地址、`Accept: application/octet-stream` 下载二进制和 `checksums.txt`。
- 404 的提示信息与文档补充 token 的配置说明。
- node 升级仍然从 hub 的 `/download/neu` 下载，不需要 token。

## [v0.1.0] - 2026-12-06

首个 MVP 版本。

### 新增

- 单用户登录、一次性接入码、node token；Web Push 与 Bark 通知。
- 机器列表与在线状态，CPU / 内存 / 磁盘 / GPU / `claude` 版本概览。
- 扫描原生 Claude Code transcript，列出历史会话，一键新建 / 恢复；`claude --session-id` + tmux 运行。
- 终端 PTY 实时流、快捷按键；聊天视图（Markdown、工具调用、思考折叠）与原始终端切换。
- Claude Code hooks：等待确认 / 完成 / 会话开始结束；终端选项解析成按钮，永不自动批准。
- 跨机器日报：本地提取事实，可选用任意在线机器的 Claude Code 按自定义模板成稿。
- 安装脚本、systemd user service、`neu doctor`、内置 autocert（可选）。
- 版本管理：git tag 发版、`neu update`、PWA 内一键升级 hub / node、node 自动升级；`v*` tag 由 GitHub Actions 构建全平台二进制、生成 `checksums.txt` 并创建 Release。

### 修复

- 会话列表在大型 transcript 上超时；「继续」能正确载入历史并恢复。
- 按 session id 找到孤儿 transcript，并选中真正包含对话的那份。
- 等 Claude 的 TUI 就绪后再发送初始 prompt，避免首条消息丢失。
- 给前端资源加版本号，避免升级后被 HTTP 缓存遮蔽。
- 修复 sheet 表单提交、会话页溢出视口的问题。
- 提供跨平台 node 二进制，并在缺失时给出说明；文档补充交叉编译方式。

[Unreleased]: https://github.com/kanson1996/neutrino/compare/v0.1.1...HEAD
[v0.1.1]: https://github.com/kanson1996/neutrino/compare/v0.1.0...v0.1.1
[v0.1.0]: https://github.com/kanson1996/neutrino/releases/tag/v0.1.0
