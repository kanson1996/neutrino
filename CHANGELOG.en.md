# Changelog

English | [简体中文](CHANGELOG.md)

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org/).

**Every release from now on appends a section to this file**: write new changes under `[Unreleased]`, and when releasing, rename it to the version number and add the date and comparison link; released versions are never rewritten.

## [Unreleased]

## [v0.2.0] - 2026-12-12

### Added

- English-first UI: the PWA, server messages, notifications, daily reports and CLI default to English; Chinese stays available in Settings → Language, with `?lang=zh` or `NEUTRINO_LANG` as overrides.
- `docker compose up -d` runs the hub with a persistent volume; an optional Caddy profile terminates TLS.
- Installable with Go: `go install github.com/kanson1996/neutrino/cmd/neu@v0.2.0` (Go 1.26.12+).
- README screenshots and a phone-takeover demo, plus a repository social preview.

### Changed

- The interface defaults to English. Existing Chinese users can switch in Settings → Language or open the hub with `?lang=zh`; the hub stores the choice and uses it for notifications and node messages.
- Notification bodies no longer contain transcript text by default; opt in with `notify_include_summary` in `node.json`.
- The canonical module path is `github.com/kanson1996/neutrino`.
- Session pages open at the latest message, follow new output only while you are near the bottom, and collapse tool calls and tool output into one-line expandable rows.

### Fixed

- Pre-release audit fixes: login and enrollment rate limits, trusted-proxy support, session-cookie rotation on password change, node liveness pings, terminal reconnect after sleep or network changes, and lower write amplification.
- Long permission-prompt options no longer overflow on phones; on desktop the composer and its key row no longer sit under the floating tab bar.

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

[Unreleased]: https://github.com/kanson1996/neutrino/compare/v0.2.0...HEAD
[v0.2.0]: https://github.com/kanson1996/neutrino/compare/v0.1.1...v0.2.0
[v0.1.1]: https://github.com/kanson1996/neutrino/compare/v0.1.0...v0.1.1
[v0.1.0]: https://github.com/kanson1996/neutrino/releases/tag/v0.1.0
