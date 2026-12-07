package node

import (
	"context"
	"encoding/json"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/transcript"
)

func (m *Manager) Digest(p protocol.DigestParams) (protocol.DigestResult, error) {
	from, to, err := parseRange(p.From, p.To)
	if err != nil {
		return protocol.DigestResult{}, err
	}
	metas, err := transcript.ScanSessions(m.cfg.ClaudeDir)
	if err != nil {
		return protocol.DigestResult{}, err
	}
	res := protocol.DigestResult{NodeID: m.cfg.NodeID, NodeName: m.cfg.Name}
	seen := map[string]bool{}
	for _, meta := range metas {
		if meta.LastActive < from.UnixMilli() || meta.LastActive > to.UnixMilli() {
			continue
		}
		if seen[meta.ID] {
			continue
		}
		seen[meta.ID] = true
		sess, err := transcript.ParseFile(meta.Path)
		if err != nil {
			res.Warnings = append(res.Warnings, "无法读取会话 "+meta.ID)
			continue
		}
		d := summarizeSession(sess)
		if len(d.UserPrompts) == 0 && len(d.Summaries) == 0 && len(d.Tools) == 0 && len(d.GitLog) == 0 {
			continue
		}
		res.Sessions = append(res.Sessions, d)
	}
	sort.Slice(res.Sessions, func(i, j int) bool { return res.Sessions[i].Title < res.Sessions[j].Title })
	return res, nil
}

func summarizeSession(sess *transcript.Session) protocol.SessionDigest {
	d := protocol.SessionDigest{SessionID: sess.Meta.ID, Cwd: sess.Meta.Cwd, Title: sess.Meta.Title}
	files := map[string]bool{}
	commands := map[string]bool{}
	tools := map[string]bool{}
	seenPrompt := map[string]bool{}
	for _, msg := range sess.Messages {
		if msg.IsSidechain {
			continue
		}
		for _, b := range msg.Blocks {
			switch b.Type {
			case "text":
				if msg.Role == "user" {
					t := cleanFact(b.Text, 220)
					if t != "" && !seenPrompt[t] && len(d.UserPrompts) < 3 {
						seenPrompt[t] = true
						d.UserPrompts = append(d.UserPrompts, t)
					}
				} else if msg.Role == "assistant" {
					t := cleanFact(b.Text, 600)
					if t != "" && len(d.Summaries) < 4 {
						d.Summaries = append(d.Summaries, t)
					}
				}
			case "tool_use":
				info := toolInfo(b)
				key := b.Name + "|" + info
				if !tools[key] {
					tools[key] = true
					d.Tools = append(d.Tools, protocol.ToolFact{Name: b.Name, Info: info})
				}
				if (b.Name == "Edit" || b.Name == "Write" || b.Name == "Read") && info != "" {
					files[info] = true
				}
				if b.Name == "Bash" && info != "" {
					commands[info] = true
				}
			case "tool_result":
				if b.IsError {
					t := cleanFact(b.Content, 220)
					if t != "" && len(d.Errors) < 5 {
						d.Errors = append(d.Errors, t)
					}
				}
			}
		}
	}
	d.Files = sortedKeys(files, 12)
	d.Commands = sortedKeys(commands, 12)
	if len(d.Tools) > 18 {
		d.Tools = d.Tools[:18]
	}
	if len(d.Summaries) > 3 {
		d.Summaries = d.Summaries[len(d.Summaries)-3:]
	}
	if sess.Meta.Cwd != "" {
		d.GitLog = gitLog(sess.Meta.Cwd, sess.Meta.LastActive)
		d.GitDiffstat = gitDiffstat(sess.Meta.Cwd)
	}
	return d
}

func toolInfo(b protocol.Block) string {
	if len(b.Input) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(b.Input, &m) != nil {
		return ""
	}
	for _, key := range []string{"file_path", "path", "command", "pattern", "url", "query"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return cleanFact(v, 180)
		}
	}
	return ""
}

func parseRange(from, to string) (time.Time, time.Time, error) {
	loc := time.Local
	now := time.Now().In(loc)
	if from == "" {
		from = now.Format("2006-01-02")
	}
	start, err := time.ParseInLocation("2006-01-02", from, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	if to == "" {
		to = from
	}
	end, err := time.ParseInLocation("2006-01-02", to, loc)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	end = end.Add(24*time.Hour - time.Millisecond)
	return start, end, nil
}

func cleanFact(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func sortedKeys(m map[string]bool, limit int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

func gitLog(cwd string, around int64) []string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	since := time.UnixMilli(around).Add(-24 * time.Hour).Format(time.RFC3339)
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "log", "--since="+since, "--oneline", "-8").Output()
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func gitDiffstat(cwd string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", cwd, "diff", "--stat").Output()
	if err != nil {
		return ""
	}
	return cleanFact(string(out), 500)
}
