package i18n

// enMessages is the source of truth. Every key here must also exist in
// zhMessages; the parity test enforces it.
var enMessages = map[string]string{
	// Hub API errors.
	"hub.err.invalid_request":           "invalid request",
	"hub.err.login_required":            "login required",
	"hub.err.origin_not_allowed":        "origin not allowed",
	"hub.err.too_many_attempts":         "too many attempts; try again later",
	"hub.err.password_required":         "password is required",
	"hub.err.server_busy":               "server busy; try again later",
	"hub.err.wrong_password":            "wrong password",
	"hub.err.too_many_enroll":           "too many enrollment attempts; try again later",
	"hub.err.enroll_invalid":            "enrollment code is invalid or expired",
	"hub.err.node_required":             "node is required",
	"hub.err.node_and_cwd_required":     "node and cwd are required",
	"hub.err.text_required":             "text is required",
	"hub.err.key_required":              "key is required",
	"hub.err.date_invalid":              "date must be YYYY-MM-DD",
	"hub.err.unknown_node":              "unknown node",
	"hub.err.report_not_found":          "report not found",
	"hub.err.report_job_not_found":      "report job not found",
	"hub.err.invalid_subscription":      "invalid subscription",
	"hub.err.lang_invalid":              "lang must be en or zh",
	"hub.err.node_and_session_required": "node and session are required",
	"hub.err.node_not_found":            "node not found",
	"hub.err.node_is_offline":           "node is offline",
	"hub.push.bad_url":                  "invalid endpoint URL",
	"hub.push.https":                    "push endpoint must use https",
	"hub.push.credentials":              "push endpoint must not contain credentials",
	"hub.push.no_host":                  "push endpoint has no host",
	"hub.push.private":                  "push endpoint must be a public address",

	// Hub self-update and node update errors.
	"hub.update.dev_build":       "the running build is a development build (%s); refusing to overwrite it—use force to upgrade anyway",
	"hub.update.up_to_date":      "already up to date at %s",
	"hub.update.failed":          "upgrade failed: %v",
	"hub.update.node_offline":    "%s is offline; cannot upgrade",
	"hub.update.no_release":      "no stable release is available yet",
	"hub.update.node_up_to_date": "%s is already up to date at %s",
	"hub.update.no_binary":       "this hub does not carry a %s/%s binary; run `make dist` on the build machine and put the output in the hub data directory's dist/ then retry",
	"hub.update.node_failed":     "%s upgrade failed: %v",

	// Daily reports: facts, warnings and the generation prompt.
	"report.offline":              "%s is offline",
	"report.node_offline_run":     "%s is offline; cannot run Claude",
	"report.claude_empty":         "Claude on %s returned no content",
	"report.generate_failed":      "%s failed to generate the report: %v",
	"report.invalid_date":         "invalid date: %v",
	"report.list_nodes_failed":    "failed to read the machine list: %v",
	"report.truncated":            "\n…(raw notes were too long; truncated)",
	"report.prompt.intro":         "You are a rigorous technical assistant. Turn raw work notes into a daily work report in English.\n\n",
	"report.prompt.requirements":  "Requirements:\n",
	"report.prompt.rule_facts":    "- Use only facts from the raw notes; never invent projects, numbers, filenames or conclusions.\n",
	"report.prompt.rule_omit":     "- Omit sections with no information; do not write \"none\" or \"TBD\".\n",
	"report.prompt.rule_markdown": "- Output the Markdown body directly, with no explanation, preamble or code fences.\n\n",
	"report.prompt.date":          "Date: %s\n\n",
	"report.prompt.template":      "Follow this template exactly:\n\n",
	"report.prompt.extra":         "\n\nExtra requirements (take precedence):\n",
	"report.prompt.raw":           "\n\nRaw notes:\n\n",
	"report.title":                "# Daily Work Report · %s\n\n",
	"report.empty":                "No sessions were collected today.\n",
	"report.fallback_node":        "Node",
	"report.fallback_session":     "Session",
	"report.cwd":                  "- Directory: `%s`\n",
	"report.prompts":              "- Requests: %s\n",
	"report.summaries":            "- Progress: %s\n",
	"report.files":                "- Files changed: %s\n",
	"report.commands":             "- Key commands: %s\n",
	"report.gitlog":               "- Recent commits: %s\n",
	"report.diffstat":             "- Uncommitted changes: %s\n",
	"report.errors":               "- Errors: %s\n",
	"report.warnings_header":      "## Collection notes\n\n",
	"report.join.prompts":         "; ",
	"report.join.files":           ", ",
	"report.join.commands":        ", ",
	"report.join.gitlog":          "; ",
	"report.join.errors":          "; ",

	// Node: notifications and session errors.
	"node.hook.permission_title":             "Approval needed",
	"node.hook.permission_body":              "Claude needs your approval for an action",
	"node.hook.idle_title":                   "Claude is waiting",
	"node.hook.idle_body":                    "Claude is waiting for you",
	"node.hook.done_title":                   "Task complete",
	"node.hook.done_body":                    "This round is done; you can plan the next step",
	"node.session.terminal_not_ready_title":  "Terminal not ready",
	"node.session.prompt_not_sent":           "Initial message for session %q was not sent: %v",
	"node.session.new_title":                 "New session",
	"node.session.resumed_title":             "Resumed session",
	"node.session.terminal_not_ready":        "Terminal not ready: handle the trust dialog in the terminal, or wait for Claude to finish starting and retry",
	"node.session.exited_immediately":        "Claude exited immediately after starting, so the initial message could not be sent",
	"node.session.exited_immediately_resume": "Claude exited immediately after starting, so the session could not be resumed",
	"node.session.no_transcript":             "Session %s has no transcript and cannot be resumed (it may have exited during its last start)",
	"node.session.restore_failed":            "failed to restore transcript %s: %v",
	"node.session.tmux_conflict":             "tmux session name conflict; cannot create a terminal for session %s",
	"node.digest.timeout":                    "Incomplete facts: collection timed out; %d sessions were not processed",
	"node.digest.read_failed":                "failed to read session %s: %v",
	"node.digest.git_timeout":                "Incomplete facts: git collection timed out for %s",
	"node.report.prompt_empty":               "report prompt is empty",
	"node.report.timeout":                    "Claude generation timed out (%s)",
	"node.report.failed":                     "claude failed: %s",
	"node.report.empty":                      "claude returned no content",
	"node.upgrade.empty_target":              "upgrade target version is empty",
	"node.upgrade.in_progress":               "an upgrade is already in progress; try again later",
	"node.upgrade.download_failed":           "failed to download the new version: %v",
	"node.upgrade.install_failed":            "failed to install the new version: %v",
	"transcript.fallback_title":              "Session %s",

	// Update package.
	"update.disabled":                  "update checks are disabled (NEUTRINO_DISABLE_UPDATE_CHECK)",
	"update.no_release":                "no visible release for %s: set NEUTRINO_GITHUB_TOKEN (or GITHUB_TOKEN) for private repositories, or publish a tagged release",
	"update.latest_query_failed":       "failed to query the latest release: %s %s",
	"update.release_no_tag":            "the latest release has no tag",
	"update.download_failed":           "download failed: %s",
	"update.checksums_download_failed": "failed to download checksums: %s",
	"update.checksum_mismatch":         "checksum mismatch (want %s, got %s)",
	"update.verify_run_failed":         "the new binary failed to run: %v %s",
	"update.verify_empty_version":      "expected version is empty",
	"update.verify_parse_failed":       "cannot parse the new binary's version output: %s",
	"update.verify_version_mismatch":   "new binary version mismatch (want %s, got %s): %s",
	"update.checksums_missing":         "the release has no checksums.txt; refusing to install",
	"update.checksums_asset_missing":   "checksums.txt does not list %s; refusing to install",
	"update.backup_failed":             "failed to back up the old binary: %v",
	"update.replace_failed":            "failed to replace the binary: %v",
	"update.up_to_date":                "already up to date at %s",
	"update.no_asset":                  "latest version %s has no %s binary",
	"update.missing_asset":             "the latest release is missing the %s asset",

	// CLI.
	"cli.usage": `neutrino — the remote control for Claude Code

usage:
  neu hub init     [--listen 127.0.0.1:8787] [--public-url URL] [--domain DOMAIN] [--trusted-proxies CIDRS] [--force]
  neu hub serve    [--config PATH]
  neu hub passwd   [--config PATH]
  neu node join    --hub URL --code CODE [--name NAME] [--roots PATH,PATH]
  neu node serve   [--config PATH]
  neu hooks install|uninstall [--settings PATH] [--config PATH]
  neu hook         [--config PATH]          (called by Claude Code; do not run manually)
  neu status       [--config PATH]
  neu attach <id>  [--config PATH]
  neu doctor       [--config PATH]
  neu update       [--check] [--force] [--repo OWNER/NAME]
  neu version
`,
	"cli.update.current":    "Current version:",
	"cli.update.latest":     "Latest version:",
	"cli.update.available":  "Update available: %s -> %s",
	"cli.update.notes":      "Release notes:",
	"cli.update.dev":        "This is a development build (dev); it will not be overwritten automatically—use --force if needed",
	"cli.update.up_to_date": "Already up to date",
	"cli.update.upgraded":   "Upgraded: %s -> %s (the old binary was backed up as <exe>.old)",
	"cli.update.restart":    "Restart to apply: systemctl --user restart neu-node, or restart the hub process",
}
