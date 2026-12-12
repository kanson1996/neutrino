# neutrino

English | [简体中文](README.zh-CN.md)

[![ci](https://github.com/kanson1996/neutrino/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/kanson1996/neutrino/actions/workflows/ci.yml)
[![release](https://img.shields.io/github/v/release/kanson1996/neutrino?label=release)](https://github.com/kanson1996/neutrino/releases/latest)
[![license](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

> Put `ssh → tmux → cd → claude` into a single interface.
> Not a new agent — just a remote control for native Claude Code.

neutrino is a self-hosted, single-user control plane: one hub manages native Claude Code sessions across multiple machines. Open the same PWA on your phone or computer to resume sessions, watch terminals, handle permission prompts, receive notifications, and generate cross-machine daily reports.

![neutrino: all your Claude Code sessions, one place](docs/assets/home.png)

- **Native**: Sessions are Claude Code's own sessions. Any session created in neutrino will always show up under `claude --resume` when you SSH into the machine.
- **Zero sync**: Transcripts, code, and artifacts stay on the original machine; the hub only caches metadata.
- **Escape hatch**: tmux is underneath. If the hub or node goes down, `ssh + tmux attach` still lets you keep working.
- **Single binary**: One `neu` is the hub, the node, and the CLI at once; the bbolt KV store, notifications, and frontend assets are all embedded.

To understand why this exists, see [background.md](background.md) (in Chinese). See [design.md](design.md) (in Chinese) for the design document, [USER_GUIDE.en.md](USER_GUIDE.en.md) for the user guide, and [DEPENDENCIES.md](DEPENDENCIES.md) (in Chinese) for the dependency details.

## Take over from your phone

claude is about to run `git push` on your workstation while you are away from your desk. neutrino sends the permission prompt to your phone: approve it there, watch the same terminal keep working, and reply when the job is done — all on the machine where the session actually runs.

![Approving a Claude Code permission prompt from a phone](docs/assets/takeover.gif)

| All sessions across machines | Session detail |
| --- | --- |
| ![Session list across machines](docs/assets/sessions.png) | ![Session detail with a permission prompt](docs/assets/session.png) |

## Why neutrino

neutrino is a self-hosted control plane, not an agent workbench or a native mobile app. It is for people who already run Claude Code on more than one machine and want one place to check on all of them without moving transcripts or code off those machines.

| | neutrino | [Official Claude Code Remote Control](https://code.claude.com/docs/en/remote-control) | Agent workbenches and native apps |
| --- | --- | --- | --- |
| Control plane | Your hub and your nodes | Anthropic's app and a local server | Their app, relay, or desktop |
| Transcripts and code | Stay on your nodes; the hub stores metadata only | Code stays local; the transcript is stored on Anthropic servers while connected | On your machine, or through the app's relay |
| Session model | Native Claude Code; `claude --resume` works | Native local session | Their own runtime or a wrapper |
| Multiple machines | One hub, many nodes | One server per machine; no shared hub | Varies by product |
| If the control plane is down | `ssh + tmux attach` keeps working | Remote access ends; the local terminal keeps working | Depends on the product |
| Account / telemetry | None | Claude account on a paid plan | Usually an account or relay |

**Choose something else if** you want a polished native iOS/Android app with end-to-end encryption ([Happy](https://github.com/slopus/happy)), a full agent workbench with parallel agents, worktrees, and PRs ([Paseo](https://github.com/getpaseo/paseo)), control from Telegram or email ([Claude-Code-Remote](https://github.com/JessyTsui/Claude-Code-Remote)), or only need to reach a single local session from your phone ([official Remote Control](https://code.claude.com/docs/en/remote-control)).

This comparison is a snapshot (2026-12), not a verdict. Each tool is good at different things; neutrino stays small on purpose.

---

## Architecture

```
Phone / desktop (PWA)
        │ HTTPS + WSS
        ▼
hub (an always-on server)
  auth · node routing · notifications · daily reports · bbolt
        ▲
        │ node dials outbound WSS (no public port needed)
   ┌────┼──────────────┬──────────────┐
node cloud-01      node cloud-02   node gpu-3090 / laptop
   │                   │
tmux + native claude    ...
~/.claude/projects/**/*.jsonl
```

- Nodes run as your Unix user; they need no root and open no inbound ports.
- The hub never stores session content; transcripts always live on the node.
- Single-user by design; colleagues each use their own hub instance, so no multi-tenancy is needed.

## Implemented (MVP)

- Single-user login, one-time join codes, node tokens, Web Push / Bark notifications.
- Machine list, online status, and an overview of CPU/memory/disk/GPU/`claude` versions.
- Scans native transcripts and lists historical sessions; one-click create / resume.
- Runs native `claude --session-id` in tmux; live terminal PTY streaming; shortcut keys.
- Chat view (Markdown, tool calls, collapsible thinking, polling refresh) and raw terminal toggle.
- Claude Code hooks: waiting for confirmation / done / session start and end; terminal screens are parsed into option buttons, but nothing is ever auto-approved.
- Cross-machine daily reports: facts are extracted locally; optionally, Claude Code on any online machine turns a custom template + extra message into a report that you can edit, copy, and download.
- Install script, systemd user service, `neu doctor`, built-in autocert (optional).
- Release management: publish from git tags, `neu update`, one-click hub / node upgrades in the PWA, automatic node upgrades.

**Not yet implemented (see [roadmap](ROADMAP.en.md))**: scheduled daily reports, managing background `claude agents` sessions, a device management page, structured auditing, image/video artifact previews, multi-user/team sharing.

## Download and install

If you'd rather not build it yourself, download a prebuilt binary straight from [Releases](https://github.com/kanson1996/neutrino/releases/latest):

| Platform | File |
| --- | --- |
| macOS (Apple Silicon) | `neu-darwin-arm64` |
| macOS (Intel) | `neu-darwin-amd64` |
| Linux (x86_64) | `neu-linux-amd64` |
| Linux (arm64) | `neu-linux-arm64` |

```bash
# Apple Silicon Mac as an example; substitute the file for your platform from the table above
curl -fLO https://github.com/kanson1996/neutrino/releases/latest/download/neu-darwin-arm64
chmod +x neu-darwin-arm64

# Optional: verify the download with checksums.txt from the same release
curl -fLO https://github.com/kanson1996/neutrino/releases/latest/download/checksums.txt
sha256sum -c checksums.txt --ignore-missing   # on macOS use shasum -a 256 -c checksums.txt --ignore-missing
```

What you download is a single `neu` executable (hub, node, and CLI are the same binary). You can `mv neu-darwin-arm64 neu` and put it on your `PATH`, or invoke it by absolute path. Then follow the `hub init` / `hub serve` / `node join` steps in [Quick start (local)](#quick-start-local); to deploy the hub to a server, see [Deploying to a server](#deploying-to-a-server); to upgrade, see [Releases and upgrades](#releases-and-upgrades).

Or install with Go 1.26.12+:

```bash
go install github.com/kanson1996/neutrino/cmd/neu@v0.2.0
```

> Windows is not supported yet: there are no prebuilt Windows binaries, and the node has only been verified on Linux / macOS.

## Quick start (local)

Dependencies: Go 1.26.12+, Node 22+ (only for building the frontend), tmux, Claude Code CLI.

> To run the hub in a container instead, see [Option D: Docker Compose](#option-d-docker-compose-hub-only).

```bash
make build                  # npm ci + esbuild + go build -> bin/neu (native architecture only)
./bin/neu hub init --listen 127.0.0.1:8787 --password 'change-me-now'
./bin/neu hub serve
```

> `make build` produces a binary for the **build machine's own platform** (for example `darwin/arm64` on an Apple Silicon Mac).
> Copying it to a Linux server fails with `cannot execute binary file: Exec format error`; use
> `make linux-amd64` / `make linux-arm64` instead (outputs `bin/neu-linux-<arch>`), or `make dist` to build binaries for all platforms.
> `./bin/neu version` prints the binary's platform, which makes this easy to confirm.

Open <http://127.0.0.1:8787> and log in with the password you just set; get a join code under "Me → Join machines". Run the following on this machine or another one (replace `127.0.0.1` with the hub address for remote machines):

```bash
./bin/neu node join --hub http://127.0.0.1:8787 --code <CODE> --name my-node
./bin/neu hooks install --config ~/.config/neutrino/node.json
./bin/neu node serve
```

`install.sh` runs `node join` and `hooks install` automatically. In another terminal you can run `./bin/neu doctor` to check tmux, claude, hooks, and hub connectivity.

> `node join` allows directories under `$HOME` by default; use `--roots /path/a,/path/b` to narrow that.
> Hooks use a Unix socket in the data directory by default and occupy no port; `--hook-listen 127.0.0.1:7788` is also supported.

## Deploying to a server

### Option A: Hub terminates TLS directly (built-in autocert)

You need a domain with 80/443 pointing at the hub server, and the process needs permission to bind ports 80/443.

```bash
sudo ./bin/neu hub init --domain hub.example.com --listen 0.0.0.0:443 --public-url https://hub.example.com
sudo ./bin/neu hub serve
```

### Option B: Behind Caddy / Nginx (recommended if you already have a reverse proxy)

```bash
./bin/neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
./bin/neu hub serve
```

The reverse proxy forwards `https://hub.example.com` to `127.0.0.1:8787` and supports WebSocket. Caddy example:

```caddyfile
hub.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

If the hub is behind a reverse proxy, add the proxy's address to `trusted_proxies` in `hub.json` (or pass `--trusted-proxies` to `hub init`) so login rate limiting sees the real client IP:

```json
"trusted_proxies": ["127.0.0.1/32"]
```

Only `X-Forwarded-For` from these peers is honored; leave the list empty when clients connect directly to the hub.

### Option C: Internal network / Tailscale only

Bind `--listen` to an internal address or `127.0.0.1`, and access it via Tailscale Serve / your company VPN. Web Push requires a secure context; Tailscale HTTPS domains work.

### Option D: Docker Compose (hub only)

```bash
NEUTRINO_ADMIN_PASSWORD='change-me-now' \
NEUTRINO_PUBLIC_URL='https://hub.example.com' \
docker compose up -d
```

The image runs the hub only. Nodes are not containerized: they need the host's tmux, Claude Code CLI, and `$HOME`, so install the `neu` binary on each node machine and run `neu node serve` there.

`NEUTRINO_ADMIN_PASSWORD` (at least 8 characters) is only used on the first start, when `/data/config/hub.json` does not exist yet; later starts reuse the config stored in the `neutrino-data` volume. `NEUTRINO_PUBLIC_URL` must be the URL browsers and nodes actually use — the container listens on `0.0.0.0:8787`, so the auto-derived URL would be `127.0.0.1` and unreachable from other devices. The named volume inherits `/data`'s owner (uid 10001) from the image on first creation; with a bind mount, `chown` it yourself.

For TLS, set `NEUTRINO_PUBLIC_URL=https://your.domain`, edit `docker/Caddyfile`, and start the optional Caddy service with `docker compose --profile tls up -d`; otherwise keep the hub behind your existing reverse proxy.

### Machine join script

The PWA's "Join machines" page generates a one-line command, for example:

```bash
curl -fsSL https://hub.example.com/install.sh | sh -s -- --code ABCD2345
```

The script downloads the matching `neu` for the current platform, runs `node join`, installs the Claude Code hooks, and on Linux creates a systemd user service. On macOS it prompts you to start `neu node serve` manually.

> `/download/neu` serves the hub's own binary by default. To ship releases for other architectures, run `make dist` first and put `dist/neu-<os>-<arch>` next to the hub executable (`<bin>/dist/`), in a `dist/` directory inside the hub data directory, or in the directory specified by `NEUTRINO_DIST_DIR`; otherwise the hub returns 404.
>
> Typical scenario: the hub runs on a Linux server, and the join command on a Mac fails with `404` (`downloading neutrino for darwin/arm64`).
> In that case build `make dist` on the Mac, then upload:
>
> ```bash
> make dist
> scp dist/neu-darwin-arm64 you@server:~/dist/   # or ~/.local/share/neutrino/dist/
> # if dist is not next to the hub binary, set the environment variable and restart the hub:
> NEUTRINO_DIST_DIR=$HOME/dist neu hub serve
> ```
>
> Then run the same `curl ... install.sh | sh -s -- --code ...` command on the Mac again.

> If the target machine reports `Exec format error`, the binary you copied belongs to another platform (usually a Mac): rebuild with
> `make linux-amd64` (or `make linux-arm64`) and copy `bin/neu-linux-<arch>` to the server.
> `./bin/neu doctor` / `./bin/neu version` print `GOOS/GOARCH`.

## Releases and upgrades

### Version numbers

Versions are injected at build time via `-ldflags`, sourced from the git tag:

- Release: `git tag v0.2.0 && git push origin v0.2.0`;
- Local development builds without a tag report `dev` (`neu version` also shows the commit and platform).

`make build` / `make dist` read the current tag automatically (you can also run `make dist VERSION=v0.2.0`). After a `v*` tag is pushed, GitHub Actions (`.github/workflows/release.yml`) builds `dist/neu-<os>-<arch>`, generates `checksums.txt`, and creates a Release.

### Checking and upgrading

```bash
neu update --check        # check only
neu update                # download and replace the current binary (keeps <exe>.old)
neu update --repo owner/name   # private fork / mirror
```

`neu update --check` and the hub's update checks call the GitHub Releases API. The repository is public, so no token is needed by default; `NEUTRINO_UPDATE_REPO` selects another repository, and `NEUTRINO_DISABLE_UPDATE_CHECK=1` disables update checks entirely.

Only for a **private fork / mirror**, or to avoid GitHub's rate limits on anonymous requests, do you need to set `NEUTRINO_GITHUB_TOKEN` (or `GITHUB_TOKEN`); a fine-grained token only needs **Contents: Read** for that repository. Set the environment variable for `neu update` and the hub process where needed, for example with systemd:

```ini
[Service]
Environment=NEUTRINO_GITHUB_TOKEN=github_pat_xxx
```

Node upgrades need no token: they download from the hub's `/download/neu`. The hub checks once 30 seconds after startup, then refreshes every 6 hours; results are cached for 30 minutes, and you can refresh manually at any time. Restart the hub / node service to apply a replacement.

### Upgrading from the PWA

"Me → Version & upgrades":

- **hub**: shows the current/latest version; click "Check for updates" to refresh immediately; when a new version exists, "Upgrade and restart" downloads, verifies, and replaces the binary in place, then re-execs automatically (the page reconnects on its own);
- **node**: lists each machine's version, whether it is behind, and whether auto-update is enabled; clicking "Upgrade" makes that node download the matching binary from the hub's `/download/neu?os=&arch=`, verify the version, and restart automatically. tmux sessions are unaffected.

Node auto-update (the hub pushes after discovering a new release): add `--auto-update` when joining, or edit `node.json` to set `"auto_update": true`. The install script can also pass it through:

```bash
curl -fsSL https://hub.example.com/install.sh | sh -s -- --code CODE --auto-update
```

> Node upgrades depend on the hub having a binary for the matching platform built in: run `make dist` on the build machine and put `dist/neu-<os>-<arch>` next to the hub binary, in the hub data directory's `dist/`, or in the directory specified by `NEUTRINO_DIST_DIR`. The hub itself upgrades via GitHub Releases (or the mirror pointed to by `NEUTRINO_UPDATE_API`).

## CLI

```
neu hub init [--listen ...] [--public-url ...] [--domain ...] [--trusted-proxies ...] [--password ...] [--force]
neu hub serve [--config ...]
neu hub passwd [--config ...]
neu node join --hub URL --code CODE [--name ...] [--roots ...] [--claude-dir ...]
neu node serve [--config ...]
neu hooks install|uninstall [--settings PATH] [--config PATH]
neu hook                    # called by Claude Code hooks; do not run manually
neu status [--config ...]    # list local sessions
neu attach <session-id>      # tmux attach locally
neu doctor [--config ...]
neu version
```

Default config locations (affected by `NEUTRINO_CONFIG_DIR` / `NEUTRINO_DATA_DIR`):

- hub: `~/.config/neutrino/hub.json`, data in `~/.local/share/neutrino/`
- node: `~/.config/neutrino/node.json`, data in `~/.local/share/neutrino/`
- Claude: `~/.claude` (override with `CLAUDE_CONFIG_DIR` or `--claude-dir`)

The hub config holds the Argon2id admin hash, cookie secret, and VAPID keys; the node config holds the node token and hook token. File permissions are 0600.

The server and notification language follows the language chosen in the Web UI (the most recent choice across devices wins). The CLI follows `NEUTRINO_LANG`, then `LC_ALL`/`LC_MESSAGES`/`LANG`; the default is English.

## Notifications

- Web Push: enable under "Me → Push notifications"; iOS requires 16.4+ and the PWA added to the home screen.
- Bark: set `bark_url` in `hub.json` (for example `https://api.day.app/YOUR_KEY`).
- Notification bodies are generic status text by default and contain no assistant reply, code, or file path. To include the last assistant summary (Stop) or the hook message (permission/idle) as the body, set `"notify_include_summary": true` in `node.json`. The body then passes through your browser push service and, if configured, your Bark server.
- Notifications come from Claude Code hooks; even if you run `claude` directly over SSH, they arrive as long as the hooks are installed under that user.
- On "waiting for confirmation", neutrino captures the last few terminal lines and parses the numbered options; if parsing fails, it shows only the terminal and number keys — it does not guess.

## Daily report

The "Daily report" page has two steps:

1. **Extract facts**: each node extracts user requests, Claude's summaries, changed files, key commands, errors, and git information from transcripts;
2. **Draft (optional)**: under "Generation settings", choose any online machine and use the Claude Code on it to generate a report from your Markdown template and extra message; if no machine is chosen, only the fact draft is output.

The template, extra message, machine, and model are saved on the hub and restored the next time you open the page. Claude runs as `claude -p --safe-mode --tools "" --no-session-persistence`: it loads no CLAUDE.md/skills/hooks, executes no tools, and writes no session records, so it never appears in the session list and never triggers notifications or pollutes the next day's report. The result can be edited, copied, and downloaded. Scheduled generation is not implemented yet.

## Testing

```bash
make linux-amd64 # cross-compile Linux x86_64 -> bin/neu-linux-amd64
make linux-arm64 # cross-compile Linux arm64 -> bin/neu-linux-arm64
make dist        # all-platform binaries -> dist/neu-<os>-<arch>
make test        # go test ./...
make test-race   # also runs integration tests that need tmux
make vet
make smoke       # end-to-end: hub + node + fake claude + sessions + hooks + daily report
npm run build    # verify the frontend build
```

`make smoke` needs `curl`, `tmux`, and `python3`; it never calls real Claude and consumes no model quota.

Test coverage:

- Argon2id passwords, signed cookies, tokens, and UUIDs.
- Transcript parsing (text, thinking, tool calls, tool results, Chinese, titles).
- bbolt nodes/sessions/notifications/daily reports/join codes/push subscriptions.
- Hook merging, idempotent install, uninstall preserving user hooks; event-to-notification mapping.
- Session creation, prompt sending, transcript reading, and stopping with real tmux + fake claude.
- Hub login, static assets, join codes, node WebSocket, notification persistence, install script.
- Daily report Markdown generation, permission option parsing.

Everything can be regression-tested without real Claude: the tests use a fake claude and consume no model quota.

## Repository layout

```
cmd/neu/                  CLI entry point (hub/node/hook/hooks/doctor...)
internal/
  auth/                   passwords, cookies, tokens, UUIDs
  config/                 paths, config, directory allowlist
  store/                  bbolt metadata
  transcript/             native JSONL parsing and scanning
  tmux/                   tmux command wrappers
  node/                   session management, PTY, hooks, daily report extraction, metrics
  update/                 version comparison, GitHub Release checks, self-upgrade
  hub/                    HTTP/WS, node registry, notifications, push, daily reports, upgrade orchestration
  protocol/               shared JSON types
  web/                    frontend embed
web/src/                  PWA source (vanilla JS + xterm.js)
internal/web/dist/        build output (embedded into the binary)
scripts/                  build and icon scripts
```

## Security notes

- A public hub is equivalent to a public SSH entry point. Use HTTPS and a strong password, and put it behind Tailscale / a company VPN whenever possible.
- Nodes run as your Unix user; terminals inherit all of that user's privileges (including sudo). Tighten permissions in production.
- Every Claude permission prompt requires a manual choice; neutrino never approves automatically. `bypassPermissions` should only be used in isolated environments.
- Web Push payloads pass through browser push services. By default the notification body is fixed status text; assistant replies, code, and file paths are not sent. If you opt in with `notify_include_summary`, the body can include Claude's summary or a hook message and will pass through those third-party services (and your Bark server, if configured). Notification titles still include the node name and the prompt-derived session title.
- On a shared server, each person needs their own Unix account and their own node; sharing a login means no session isolation.

## Known limitations

- Single-user; multi-user/team editions are not implemented (one instance per person is enough).
- The session list and history come from native transcripts; interactive sessions that were not started by neutrino and are not inside tmux can only be read and notified on, not taken over remotely.
- Chat refresh polls every 2 seconds rather than pushing full events; the terminal is a live WebSocket.
- The PWA is installable, but it is not an offline app: the UI needs the hub to be reachable. The service worker only handles push notifications and does not cache pages.
- Scheduled daily reports and management of background `claude agents` sessions are not implemented yet.
- Structured auditing, a device management page, and artifact previews are not implemented yet.
- `install.sh` downloads the hub's current-platform binary by default; for cross-architecture installs, use `make dist` and provide the matching files.
- Windows nodes are not supported; Linux and macOS work.

## Documentation

- [background.md](background.md) (in Chinese): why neutrino exists — starting from the everyday `ssh → tmux → claude` routine.
- [design.md](design.md) (in Chinese): the complete product and technical design.
- [USER_GUIDE.en.md](USER_GUIDE.en.md): the user-facing guide.
- [DEPENDENCIES.md](DEPENDENCIES.md) (in Chinese): Go / frontend dependency list and how to maintain it.
- [CONTRIBUTING.en.md](CONTRIBUTING.en.md): development environment, build and test, and the PR workflow.
- [SECURITY.en.md](SECURITY.en.md): how to report vulnerabilities and the threat model.
- [CHANGELOG.en.md](CHANGELOG.en.md): release history.
- [ROADMAP.en.md](ROADMAP.en.md): upcoming features in priority order.

## Feedback

- **Questions, ideas, and setups**: use [GitHub Discussions](https://github.com/kanson1996/neutrino/discussions) — Q&A for usage questions, Ideas for proposals (vote with 👍), and Show and tell for your setup.
- **Reproducible bugs**: [open an issue](https://github.com/kanson1996/neutrino/issues/new/choose). Include `neu version`, `neu doctor`, your OS, and whether the problem is on the hub or a node.
- **Security vulnerabilities**: report them privately via [SECURITY.en.md](SECURITY.en.md); do not open a public issue.

neutrino does not collect telemetry. Feedback is voluntary and happens on GitHub.
