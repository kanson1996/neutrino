package node

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/transcript"
)

// Digest facts collection used to parse every transcript from scratch and run
// two git commands per session serially. The budget bounds the whole node call
// so one huge day cannot outlive the hub's facts timeout; anything cut off is
// reported as incomplete facts rather than silently omitted.
var (
	digestGitBin     = "git"
	digestGitWorkers = 4
	digestBudget     = 12 * time.Second
	digestGitTimeout = 2 * time.Second
)

func (m *Manager) Digest(ctx context.Context, p protocol.DigestParams) (protocol.DigestResult, error) {
	from, to, err := parseRange(p)
	if err != nil {
		return protocol.DigestResult{}, err
	}
	metas, err := transcript.ScanSessionsLang(m.cfg.ClaudeDir, m.Lang())
	if err != nil {
		return protocol.DigestResult{}, err
	}
	res := protocol.DigestResult{NodeID: m.cfg.NodeID, NodeName: m.cfg.Name}
	seen := map[string]bool{}
	var matched []transcript.SessionMeta
	for _, meta := range metas {
		if meta.LastActive < from.UnixMilli() || meta.LastActive > to.UnixMilli() {
			continue
		}
		if seen[meta.ID] {
			continue
		}
		seen[meta.ID] = true
		matched = append(matched, meta)
	}

	bctx, cancel := context.WithTimeout(ctx, digestBudget)
	defer cancel()

	// Parsing goes through the shared transcript cache, so a session that was
	// just open in the UI (or digests for overlapping ranges) is not reparsed.
	sessions := make([]*transcript.Session, 0, len(matched))
	for i, meta := range matched {
		if bctx.Err() != nil {
			res.Warnings = append(res.Warnings,
				i18n.T(m.Lang(), "node.digest.timeout", len(matched)-i))
			break
		}
		sess, err := m.transcripts.Session(meta.Path)
		if err != nil {
			res.Warnings = append(res.Warnings, i18n.T(m.Lang(), "node.digest.read_failed", meta.ID, err))
			continue
		}
		sessions = append(sessions, sess)
	}

	type digestEntry struct {
		d          protocol.SessionDigest
		incomplete bool
	}
	entries := make([]digestEntry, len(sessions))
	if len(sessions) > 0 {
		workers := digestGitWorkers
		if workers > len(sessions) {
			workers = len(sessions)
		}
		if workers < 1 {
			workers = 1
		}
		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range jobs {
					d, incomplete := summarizeSession(bctx, sessions[i])
					entries[i] = digestEntry{d: d, incomplete: incomplete}
				}
			}()
		}
		for i := range sessions {
			jobs <- i
		}
		close(jobs)
		wg.Wait()
	}

	for _, e := range entries {
		d := e.d
		if e.incomplete {
			label := d.Title
			if label == "" {
				label = d.SessionID
			}
			res.Warnings = append(res.Warnings, i18n.T(m.Lang(), "node.digest.git_timeout", label))
		}
		if len(d.UserPrompts) == 0 && len(d.Summaries) == 0 && len(d.Tools) == 0 && len(d.GitLog) == 0 {
			continue
		}
		res.Sessions = append(res.Sessions, d)
	}
	sort.Slice(res.Sessions, func(i, j int) bool { return res.Sessions[i].Title < res.Sessions[j].Title })
	return res, nil
}

func summarizeSession(ctx context.Context, sess *transcript.Session) (protocol.SessionDigest, bool) {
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
	incomplete := false
	if sess.Meta.Cwd != "" {
		d.GitLog, d.GitDiffstat, incomplete = gitFacts(ctx, sess.Meta.Cwd, sess.Meta.LastActive)
	}
	return d, incomplete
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

func parseRange(p protocol.DigestParams) (time.Time, time.Time, error) {
	// New hubs send explicit boundaries computed in the hub's timezone. Prefer
	// them so a node in UTC does not report a different calendar day.
	if p.FromMS != nil && p.ToMS != nil {
		start, end := time.UnixMilli(*p.FromMS), time.UnixMilli(*p.ToMS)
		if end.Before(start) {
			return time.Time{}, time.Time{}, fmt.Errorf("invalid digest range: end is before start")
		}
		return start, end, nil
	}
	// Backward compatibility: older hubs only send YYYY-MM-DD, interpreted in
	// the node's local timezone as before.
	loc := time.Local
	now := time.Now().In(loc)
	from, to := p.From, p.To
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

func gitFacts(ctx context.Context, cwd string, around int64) ([]string, string, bool) {
	log, logErr := gitLog(ctx, cwd, around)
	if gitTimedOut(logErr) {
		return nil, "", true
	}
	diffstat, diffErr := gitDiffstat(ctx, cwd)
	if gitTimedOut(diffErr) {
		return log, "", true
	}
	return log, diffstat, false
}

// gitTimedOut reports whether a git error came from the per-command timeout as
// well as the overall digest budget; both mean the facts are incomplete.
func gitTimedOut(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}

func gitLog(ctx context.Context, cwd string, around int64) ([]string, error) {
	cctx, cancel := context.WithTimeout(ctx, digestGitTimeout)
	defer cancel()
	since := time.UnixMilli(around).Add(-24 * time.Hour).Format(time.RFC3339)
	out, err := exec.CommandContext(cctx, digestGitBin, "-C", cwd, "log", "--since="+since, "--oneline", "-8").Output()
	if err != nil {
		if cctx.Err() != nil {
			return nil, cctx.Err()
		}
		return nil, err
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, nil
}

func gitDiffstat(ctx context.Context, cwd string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, digestGitTimeout)
	defer cancel()
	out, err := exec.CommandContext(cctx, digestGitBin, "-C", cwd, "diff", "--stat").Output()
	if err != nil {
		if cctx.Err() != nil {
			return "", cctx.Err()
		}
		return "", err
	}
	return cleanFact(string(out), 500), nil
}
