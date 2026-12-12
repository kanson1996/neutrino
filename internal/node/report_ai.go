package node

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

const (
	defaultReportTimeout = 3 * time.Minute
	maxReportTimeout     = 10 * time.Minute
)

// Report runs Claude Code headless (`claude -p`) on this machine and returns
// the Markdown it wrote. It is used to turn the collected work facts into a
// daily report. Prompt construction stays on the hub so templates and wording
// can change without upgrading nodes.
//
// The run is deliberately isolated:
//   - --no-session-persistence keeps it out of the session list / transcripts,
//     so report runs never pollute the next digest;
//   - --safe-mode ignores the user's CLAUDE.md, skills, plugins and hooks, so
//     the output only depends on the facts we send;
//   - --tools "" disables all built-in tools, so it can only rewrite the facts
//     it is given and cannot touch the machine;
//   - NEUTRINO_HOOK_DISABLED is kept as a second guard in case a hook slips
//     through and would otherwise notify the inbox.
func (m *Manager) Report(p protocol.ReportParams) (protocol.ReportResult, error) {
	prompt := strings.TrimSpace(p.Prompt)
	if prompt == "" {
		return protocol.ReportResult{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.report.prompt_empty"))
	}
	timeout := defaultReportTimeout
	if p.TimeoutSec > 0 {
		timeout = time.Duration(p.TimeoutSec) * time.Second
	}
	if timeout > maxReportTimeout {
		timeout = maxReportTimeout
	}
	dir := filepath.Join(m.data, "report-work")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return protocol.ReportResult{}, err
	}
	args := []string{"-p", "--no-session-persistence", "--safe-mode", "--output-format", "text", "--tools", ""}
	if p.Model != "" {
		args = append(args, "--model", p.Model)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.cfg.ClaudeBin, args...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(prompt)
	cmd.Env = reportEnv()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return protocol.ReportResult{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.report.timeout", timeout))
	}
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return protocol.ReportResult{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.report.failed", tailText(msg, 600)))
	}
	md := strings.TrimSpace(stdout.String())
	if md == "" {
		return protocol.ReportResult{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.report.empty"))
	}
	return protocol.ReportResult{
		Markdown: md, NodeID: m.cfg.NodeID, NodeName: m.cfg.Name, Model: p.Model,
	}, nil
}

// reportEnv inherits the node's environment but disables hooks and the
// nested-session guard so a report can be generated from any shell.
func reportEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "NEUTRINO_HOOK_DISABLED", "CLAUDECODE":
			continue
		}
		out = append(out, kv)
	}
	return append(out, "NEUTRINO_HOOK_DISABLED=1")
}

func tailText(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}
