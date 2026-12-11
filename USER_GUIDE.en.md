# neutrino User Guide

English | [简体中文](USER_GUIDE.md)

> A remote control for Claude Code. It puts `ssh → tmux → cd → claude` into a single interface.

neutrino lets you continue Claude Code sessions running on your servers from your phone or computer: watch progress, view the terminal, handle permission prompts, receive notifications, and generate cross-machine daily reports.

It is **not** a new agent, and it does not take over how Claude Code works. It simply brings native `claude` sessions and `tmux` terminals safely onto your screen. At any time you can SSH in and continue with the original `tmux attach` / `claude --resume`.

---

## 1. Before you start

You need:

- An always-on server for the hub (a cloud server is ideal).
- A node on every machine you want to manage:
  - Three cloud servers, a home 3090 desktop, a MacBook — all work;
  - Nodes run as your regular user and do not need root;
  - The machine needs `tmux` and the Claude Code CLI.
- A domain (recommended) or Tailscale / a company VPN.

By default, one hub serves one person. Two people can each use their own hub instance; there is no need to share accounts.

## 2. Installing the hub

On the server that will host the hub:

```bash
# Download or copy the neu binary, then:
./neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
./neu hub serve
```

The terminal prints an **admin password**. It is shown only once, so save it in your password manager right away.

If you have a domain and want the hub to obtain its own HTTPS certificate:

```bash
sudo ./neu hub init --domain hub.example.com --public-url https://hub.example.com
sudo ./neu hub serve
```

This uses ports 80/443. If the server already runs Caddy/Nginx, the following is preferable:

```bash
./neu hub init --listen 127.0.0.1:8787 --public-url https://hub.example.com
```

Then have the reverse proxy forward `https://hub.example.com` to `127.0.0.1:8787` (WebSocket support required).

For internal network/Tailscale-only use, bind `--listen` to an internal address; no public domain is needed.

## 3. First login and joining machines

1. Open the hub address in a browser and enter the admin password.
2. Click "Me" in the top-right → "Join machines" to get an install command and an 8-character join code.
3. On the target machine, run:

   ```bash
   curl -fsSL https://hub.example.com/install.sh | sh -s -- --code ABCD2345
   ```

   Or manually:

   ```bash
   ./neu node join --hub https://hub.example.com --code ABCD2345 --name cloud-01
   ./neu hooks install
   ./neu node serve
   ```

4. Back in the web UI, the machine appears in the list, usually online within 10 seconds.

The install script:

- Puts `neu` at `~/.local/bin/neu`;
- Writes `~/.config/neutrino/node.json`;
- Installs the Claude Code hooks (so waiting-for-confirmation / done events can notify you);
- On Linux, creates and starts a `systemd --user` service;
- On macOS, prompts you to run `neu node serve` manually.

> Join codes are valid for 10 minutes and can be used only once.

### Which directories are allowed

Only project directories under `$HOME` are allowed by default. If your projects live in `/opt`, `/data`, etc., open them explicitly with `--roots`:

```bash
./neu node join ... --roots /home/you/work,/data/projects
```

### Multiple people on the same server

Each person must have their own Unix account and their own node. Run `node join`, `hooks install`, and `node serve` under your own account. By default the node receives hooks over a Unix socket in its data directory, so there is no port contention. Do not share a server login account.

## 4. Everyday use

### Resuming yesterday's session

Open the PWA; the first block on the home page is "Continue": recently used sessions, mixed across machines. Open one:

- If the tmux session is still alive, you take over the terminal directly;
- If it has ended, click "Continue" to resume with `claude --resume <uuid>`.

### Creating a session

1. On the home page, "+ New", or "+ New" on the machine page.
2. Choose a machine, fill in the project directory, and optionally the first prompt, model, and permission mode.
3. Once started, you land on the session page.

Permission mode follows that machine's Claude Code configuration by default. **"Skip permissions (dangerous)"** lets Claude execute commands directly; it is only recommended in isolated environments.

### Watching progress

The top half of the session page is the conversation:

- Assistant text renders as Markdown;
- Tool calls collapse into cards; click to see the arguments;
- Thinking is collapsed by default;
- The page refreshes every 2 seconds.

The "Terminal" button in the top-right switches to the full tmux terminal. On phones there is a row of shortcut keys below the terminal: Esc, Tab, arrow keys, Enter, Ctrl-C, number keys, y/n.

### Handling permission prompts

When Claude needs confirmation:

1. The home page/notification shows "Needs your confirmation";
2. Open the session and option buttons appear (for example "Allow once / Always allow / Deny");
3. Tap an option and the key is sent to the raw terminal;
4. If neutrino cannot parse the options, it shows only the terminal screen and number keys — it never guesses.

**neutrino never approves automatically.** Every choice is yours.

### Stopping a session

The "Stop" button in the top-right ends the tmux session; the transcript is kept, and you can click "Continue" later to resume. You are asked to confirm before stopping.

### Can't find a historical session?

neutrino scans `~/.claude/projects/**/*.jsonl`. Any session created by native Claude Code appears in the "Sessions" list (possibly marked "ended"). Interactive sessions that were not started by neutrino and are not inside tmux can only be read and notified on — they cannot be taken over remotely.

## 5. Notifications

Enable under "Me → Push notifications".

- **iPhone / iPad**: iOS 16.4+; add the web page to the home screen first, then open it from the home screen and enable notifications.
- **Android / desktop**: Chrome / Edge / Safari usually work directly.
- The notification body is fixed status text by default (the machine and session title still appear); no Claude reply or code is sent. To use the last Claude summary / hook message as the body, set `"notify_include_summary": true` in `node.json`; the body then passes through browser push services (and your Bark server, if configured).
- Bark is also supported: set `bark_url` in the hub's `hub.json` and restart the hub.

## 6. Daily report

The "Daily report" page:

1. Expand "Generation settings":
   - **Which machine's Claude Code to use**: pick an online machine, or "Don't call Claude" to produce only a fact draft;
   - **Model**: follow the machine configuration, or specify sonnet / opus / haiku;
   - **Daily report template**: a Markdown template supporting `{{date}}` placeholders — heading levels, sections, tone, etc.;
   - **Extra message / requirements**: for example "group by project, highlight risks and tomorrow's plan".
   Settings are saved on the hub and restored next time; you can also click "Save settings" to save immediately.
2. Pick a date (today by default) and click "Generate".
3. Wait 30–90 seconds: the hub first collects the day's facts from every machine, then hands the template + requirements + facts to the selected machine's Claude Code to draft the report.
4. You get a Markdown daily report that can be edited, copied, and downloaded.

When drafting, only the fact list is fed in, and the model is instructed not to add facts. Claude runs with no tools, no hooks, and no session records, so it never appears in the session list or triggers notifications. Choosing "Don't call Claude" uses no LLM at all and outputs only a fact draft organized by machine/project. Scheduled generation will be provided in a later version.

## 7. Recommended setup for two machines or two people

- One person: host the hub on your own always-on cloud server, and install a node on every machine.
- Two interns, each on their own:
  - Create a separate Unix account for each;
  - Run two independent hubs on the same always-on server (different ports/data directories/subdomains), or each put their hub on their own cloud server;
  - Each installs their own node and PWA;
  - Neither can see the other; no multi-user feature is needed.
- If you don't need centralized auditing, when someone leaves, just stop their hub, remove the node service, and revoke their devices and tokens.

## 8. Security recommendations

- A public hub equals a public SSH entry point: use HTTPS and a strong password, and ideally put it behind Tailscale / a company VPN.
- Nodes run as your Unix user; terminals inherit that user's privileges, including sudo. Tighten production permissions.
- Do not share the hub password with others; everyone uses their own instance.
- Back up the hub data directory (`~/.local/share/neutrino/`) regularly.
- When not in use, you can log out under "Me", or simply stop the hub.
- If you suspect the password leaked, run `neu hub passwd`: it changes the password and rotates the cookie secret; after the hub restarts, old logins on every device are invalidated.

## 9. FAQ

**Q: The machine is offline — is the task still running?**
Yes. tmux and Claude are unaffected by the hub/node. The node reconnects automatically once the network returns; you can also SSH in and `tmux attach` directly.

**Q: What if the hub goes down?**
All sessions are unaffected. SSH to the machine and keep using `tmux attach` or `claude --resume`. The node reconnects automatically once the hub is fixed.

**Q: Why is the session "ended" but the transcript still exists?**
The tmux session ended, but the history is still there. Click "Continue" to resume.

**Q: Chinese text/colors look wrong in the terminal?**
neutrino uses xterm.js and `TERM=xterm-256color`. If a program depends on specific terminal capabilities, you can SSH in and use a native terminal.

**Q: Notifications don't arrive?**
Check: browser notification permission, whether the PWA is installed (iOS), whether the hub's VAPID keys exist, whether the Claude Code hooks are installed (`neu doctor`), and whether the hub can reach the push service. Bark users should check `bark_url`.

**Q: `neu doctor` reports that hooks are not installed?**
Run `./neu hooks install`; it merges into `~/.claude/settings.json` and backs up the original file.

**Q: Does the install script download the hub's platform binary?**
Yes, by default. To install on another architecture, run `make dist` on the hub and put the matching file in the `dist/` directory next to the hub executable, or use `--claude-bin` / copy the binary manually.

**Q: Can several people share one hub?**
The current version does not do multi-user. One instance per person is safer and simpler; a team edition will come when there is a real need for centralized auditing.

**Q: Where is data stored?**
- Session transcripts: `~/.claude/projects/` on each machine;
- Hub metadata/notifications/daily reports: bbolt files in the hub data directory;
- No code or transcripts are synced to any third party.

## 10. Status reference

| Status | Meaning |
| --- | --- |
| Running | tmux is alive; Claude is working |
| Waiting for you | Claude needs permission/input |
| Idle | The turn is over; waiting for your next step |
| Ended | tmux has exited; can be resumed |
| Error | The process exited non-zero or an error occurred |
| Offline | The node is not online; last status unknown |
| Unknown | The node is online, but the session status is temporarily unavailable |

## 11. Keyboard shortcuts

- Session input box: `Enter` sends, `Shift+Enter` inserts a newline.
- Raw terminal: the full keyboard is available; on phones use the shortcut keyboard below.
- Browser: `Cmd/Ctrl + K` is not implemented yet; use the "Sessions" page to see everything.

## 12. Upgrades and releases

- **Check for new versions**: the hub checks in the background every 6 hours; you can also refresh manually in the PWA under "Me → Version & upgrades", or run `neu update --check`.
- **Upgrade the hub**: click "Upgrade and restart" in the PWA; the hub downloads the new version, verifies it, replaces the binary in place, and restarts automatically. Alternatively, run `neu update` and restart the service manually.
- **Upgrade nodes**: under "Version & upgrades", click "Upgrade" for the machine; the node downloads the matching binary from the hub and restarts automatically. Sessions in tmux are unaffected.
- **Auto-update**: add `--auto-update` when joining a node (or set `"auto_update": true` in `node.json`). When the hub detects a new version, it pushes the upgrade when the node comes online; the hub itself never silently replaces a dev build.
- **Offline environments**: set `NEUTRINO_DISABLE_UPDATE_CHECK=1` to disable remote checks, then build binaries with `make dist` and distribute them manually.
- **Private fork / mirror**: update checks/downloads require `NEUTRINO_GITHUB_TOKEN` (Contents: Read), set for the shell running `neu update` and for the hub service; the official repository is public, so no token is needed by default, and nodes download from the hub, so they need none either.

Releasing: `git tag v0.2.0 && git push origin v0.2.0`; GitHub Actions builds all-platform binaries and creates a Release.

## 13. Versions and limitations

The current release is an MVP:

- Single-user;
- Conversations refresh with 2-second polling;
- No code editing, file tree, diff, or image/video previews;
- Daily reports have no scheduled generation;
- Auto-upgrades depend on GitHub Releases and hub-embedded binaries for the matching platform; the hub restarts itself after upgrading (in-process re-exec);
- Background sessions from `claude agents` are not managed;
- No structured auditing or device management page;
- Windows nodes are not supported.

These are all on the roadmap; the core principles stay the same: **native sessions, data stays put, and you can always fall back to the command line**.
