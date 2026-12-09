# Changelog

English | [简体中文](CHANGELOG.md)

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog 1.1.0](https://keepachangelog.com/zh-CN/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/lang/zh-CN/).

**Every release from now on appends a section to this file**: write new changes under `[Unreleased]`, and when releasing, rename it to the version number and add the date and comparison link; released versions are never rewritten.

## [Unreleased]

## [v0.1.1] - 2026-12-06

### Fixed

- Release downloads returned 404 on private repositories: update checks and binary downloads now include `NEUTRINO_GITHUB_TOKEN` (falling back to `GITHUB_TOKEN` when unset), use the GitHub API asset URLs, and download binaries and `checksums.txt` with `Accept: application/octet-stream`.
- Improved the 404 message, and documented token configuration.
- Node upgrades still download from the hub's `/download/neu` and need no token.

## [v0.1.0] - 2026-12-06

Initial MVP release.

### Added

- Single-user login, one-time join codes, node tokens; Web Push and Bark notifications.
- Machine list and online status; CPU / memory / disk / GPU / `claude` version overview.
- Scans native Claude Code transcripts, lists historical sessions, and creates / resumes with one click; runs `claude --session-id` in tmux.
- Live terminal PTY streaming and shortcut keys; chat view (Markdown, tool calls, collapsible thinking) and raw terminal toggle.
- Claude Code hooks: waiting for confirmation / done / session start and end; terminal options parsed into buttons, never auto-approved.
- Cross-machine daily reports: facts extracted locally, optionally drafted by Claude Code on any online machine using a custom template.
- Install script, systemd user service, `neu doctor`, built-in autocert (optional).
- Version management: publish from git tags, `neu update`, one-click hub / node upgrades in the PWA, automatic node upgrades; `v*` tags trigger GitHub Actions to build all-platform binaries, generate `checksums.txt`, and create a Release.

### Fixed

- The session list timed out on large transcripts; "Continue" now loads history and resumes correctly.
- Orphan transcripts are found by session id, and the copy that actually contains the conversation is selected.
- The initial prompt is sent only after Claude's TUI is ready, so the first message is not lost.
- Frontend assets are versioned to avoid being masked by HTTP caches after an upgrade.
- Fixed sheet form submission and the session page overflowing the viewport.
- Provide cross-platform node binaries and explain when one is missing; document the cross-compilation steps.

[Unreleased]: https://github.com/kanson1996/neutrino/compare/v0.1.1...HEAD
[v0.1.1]: https://github.com/kanson1996/neutrino/compare/v0.1.0...v0.1.1
[v0.1.0]: https://github.com/kanson1996/neutrino/releases/tag/v0.1.0
