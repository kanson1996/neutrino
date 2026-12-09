# neutrino Roadmap

English | [简体中文](ROADMAP.md)

> This roadmap is sorted by "user value × reach ÷ implementation cost"; it is not a commitment to delivery dates. The order will shift with issues, Discussions, and real-world feedback.

## Priority levels

- **P0**: the next release; directly affects whether people can install it, understand it, and start using it.
- **P1**: the following 1–2 releases; determines whether day-to-day use feels smooth.
- **P2**: build when there is clear demand; mainly improves collaboration and reach.
- **P3 / V2**: scale and ecosystem; high cost, gather demand first.

## P0 · Lower the barrier to trying it (v0.2.x)

| Feature | Description | Status |
| --- | --- | --- |
| Bilingual Chinese/English docs | English versions of README, user guide, contributing/security/changelog, with a switcher at the top | In progress |
| First-screen screenshots and demo | 3 screenshots + a 90-second GIF at the top of the README; repository social preview | To do |
| One-command Docker deployment | Dockerfile + compose (hub + optional Caddy auto-HTTPS), keeping binaries and systemd as alternatives | To do |
| v0.2.0 release | First release after the module path normalization; `go install` works; clear upgrade notes | To do |

## P1 · Day-to-day efficiency (v0.3.x)

| Feature | Description |
| --- | --- |
| English interface | Extract PWA strings into language resources, switch by browser language, `?lang=en` overrides |
| Session search and filtering | Filter by project, node, status, keyword; unified search across machines |
| Token / cost dashboard | Aggregate usage from Claude Code transcripts into tokens and estimated cost per session, per day, per machine |
| Scheduled daily reports + AI polish | Generate automatically at 18:30 daily, polish locally with `claude -p`, keep historical versions (design.md 5.2, in Chinese) |
| Artifact previews | Open images, Markdown, and diffs from sessions directly in the PWA (design.md 11.3, in Chinese) |
| PWA install guide + phone QR login | Add to home screen on phones; the desktop shows a QR code and the phone scans it to log in to the hub (design.md 5.2, in Chinese) |
| Manage native background sessions | Read `claude agents --json` and take over with `claude attach`, no longer relying only on tmux (design.md 5.2, in Chinese) |

## P2 · Collaboration and reach (v0.4+)

| Feature | Description |
| --- | --- |
| Read-only share links | Generate a time-limited read-only link for a session or daily report to show progress to a colleague or manager (design.md 11.4, in Chinese) |
| More notification channels | Telegram, Feishu, WeCom (design.md 11.5, in Chinese) |
| Device and node management page | Online status, version, rename, remove nodes; move these from the CLI to the UI |
| Templated dispatch | Save frequently used prompts + machine + directory as templates, and dispatch multiple sessions with one click (design.md 11.8, in Chinese) |
| Multimodal input | Take or upload a photo on your phone → save it to the remote cwd → insert it into the prompt (design.md 11.2, in Chinese) |
| Structured auditing | Who did what to which node or session and when, queryable locally |

## P3 · Ecosystem and scale (V2 evaluation)

- Small team edition: shared hub + per-user isolated space, invite-only, TOTP, `owner_id` isolation (design.md 11.6, in Chinese; high cost, gather demand first).
- Homebrew and package managers: `brew install`, apt repository, Scoop.
- Windows (WSL) nodes.
- Hub high availability: dual instances + KV replication (design.md 11.7, in Chinese).
- MCP server: expose node and session capabilities to other agents.

## Explicitly out of scope (before V1)

- Code editor, diff viewer, file tree.
- Proxy model APIs, automatic permission approval, scheduling agents ourselves.
- Cloud backup, cross-machine file sync, uploading session content to third parties.
- Multi-tenancy / RBAC (the small team edition is separate and will be re-evaluated for V2).

## How to get involved

- Before starting on something, mention it in [Discussions](https://github.com/kanson1996/neutrino/discussions) or an issue to avoid duplicate work.
- Tasks suitable for first-time contributors are labeled `good first issue`: documentation proofreading, the Dockerfile, screenshot scripts, and a Homebrew formula are all good starting points.
- Release cadence: roughly one patch/minor every 2 weeks; every release updates [CHANGELOG.en.md](CHANGELOG.en.md).
