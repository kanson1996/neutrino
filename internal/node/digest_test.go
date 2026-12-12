package node

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

// setTranscriptTime pins a transcript's mtime; ScanSessions uses mtime as the
// activity time, not the timestamps inside the JSONL.
func setTranscriptTime(t *testing.T, path string, when time.Time) {
	t.Helper()
	if err := os.Chtimes(path, when, when); err != nil {
		t.Fatal(err)
	}
}

func digestTestManager(t *testing.T, base, claudeDir string, gitBin string) *Manager {
	t.Helper()
	if gitBin != "" {
		oldBin, oldWorkers, oldTimeout, oldBudget := digestGitBin, digestGitWorkers, digestGitTimeout, digestBudget
		digestGitBin = gitBin
		digestGitWorkers = 4
		digestGitTimeout = 5 * time.Second
		digestBudget = 20 * time.Second
		t.Cleanup(func() {
			digestGitBin, digestGitWorkers, digestGitTimeout, digestBudget = oldBin, oldWorkers, oldTimeout, oldBudget
		})
	}
	m, err := NewManager(&config.NodeConfig{
		NodeID: "n1", Name: "cloud-01", DataDir: filepath.Join(base, "data"),
		ClaudeDir: claudeDir, TmuxBin: "tmux", AllowedRoots: []string{base},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

// digestParamsForTest covers the fixed timestamps written by
// writeFakeTranscript (2026-12-05T10:00:00Z).
func digestParamsForTest() protocol.DigestParams {
	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	end := start.Add(24*time.Hour - time.Millisecond)
	from, to := start.UnixMilli(), end.UnixMilli()
	return protocol.DigestParams{From: "2026-12-05", To: "2026-12-05", FromMS: &from, ToMS: &to}
}

func TestDigestReusesTranscriptCache(t *testing.T) {
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "aaaaaaaa-0000-4000-8000-000000000001"
	path := writeFakeTranscript(t, claudeDir, id, project, "日报缓存")
	setTranscriptTime(t, path, time.Date(2026, 12, 5, 10, 0, 1, 0, time.UTC))
	m := digestTestManager(t, base, claudeDir, "")

	params := digestParamsForTest()
	if _, err := m.Digest(context.Background(), params); err != nil {
		t.Fatal(err)
	}
	if n := m.transcripts.Parses(path); n != 1 {
		t.Fatalf("first digest full parses = %d, want 1", n)
	}
	if _, err := m.Digest(context.Background(), params); err != nil {
		t.Fatal(err)
	}
	if n := m.transcripts.Parses(path); n != 1 {
		t.Fatalf("second digest reparsed the transcript: %d full parses", n)
	}
}

func TestDigestRunsGitConcurrently(t *testing.T) {
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gitCalls := filepath.Join(base, "git-calls.log")
	gitBin := filepath.Join(base, "fake-git")
	writeScript(t, gitBin, fmt.Sprintf(`#!/bin/sh
printf 'x\n' >> %q
sleep 0.4
echo 'abc123 fake commit'
`, gitCalls))

	const sessions = 8
	for i := 0; i < sessions; i++ {
		id := fmt.Sprintf("bbbbbbbb-0000-4000-8000-%012d", i)
		path := writeFakeTranscript(t, claudeDir, id, project, "并发生成")
		setTranscriptTime(t, path, time.Date(2026, 12, 5, 10, 0, 1, 0, time.UTC))
	}
	m := digestTestManager(t, base, claudeDir, gitBin)

	start := time.Now()
	res, err := m.Digest(context.Background(), digestParamsForTest())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sessions) != sessions {
		t.Fatalf("sessions = %d, want %d", len(res.Sessions), sessions)
	}
	raw, err := os.ReadFile(gitCalls)
	if err != nil {
		t.Fatal(err)
	}
	if calls := strings.Count(string(raw), "\n"); calls != sessions*2 {
		t.Fatalf("git calls = %d, want %d", calls, sessions*2)
	}
	// Serial execution would take 16*0.4s = 6.4s; four workers should finish
	// in roughly 1.6s. Leave ample headroom for slow CI machines.
	if elapsed > 5*time.Second {
		t.Fatalf("git work took %s; sessions were not collected concurrently", elapsed)
	}
}

func TestDigestWarnsWhenBudgetExpires(t *testing.T) {
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	gitBin := filepath.Join(base, "fake-git")
	// exec so context cancellation kills the sleeper itself; a shell waiting on
	// a child would keep the stdout pipe open and delay Wait.
	writeScript(t, gitBin, "#!/bin/sh\nexec sleep 2\n")
	for i := 0; i < 2; i++ {
		id := fmt.Sprintf("cccccccc-0000-4000-8000-%012d", i)
		path := writeFakeTranscript(t, claudeDir, id, project, "超时采集")
		setTranscriptTime(t, path, time.Date(2026, 12, 5, 10, 0, 1, 0, time.UTC))
	}
	m := digestTestManager(t, base, claudeDir, gitBin)
	m.SetLang("zh")
	digestBudget = 300 * time.Millisecond

	res, err := m.Digest(context.Background(), digestParamsForTest())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range res.Warnings {
		if strings.Contains(w, "事实不完整") {
			found = true
		}
	}
	if !found {
		t.Fatalf("budget timeout was not reported: %+v", res.Warnings)
	}
}

func TestParseRangePrefersExplicitBoundaries(t *testing.T) {
	oldLocal := time.Local
	time.Local = time.FixedZone("UTC-8", -8*3600)
	t.Cleanup(func() { time.Local = oldLocal })

	start := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	from, to := start.UnixMilli(), start.AddDate(0, 0, 1).UnixMilli()-1
	gotFrom, gotTo, err := parseRange(protocol.DigestParams{
		// Deliberately inconsistent date strings: the explicit boundaries win.
		From: "2026-12-04", To: "2026-12-04", FromMS: &from, ToMS: &to,
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotFrom.UnixMilli() != from || gotTo.UnixMilli() != to {
		t.Fatalf("explicit boundaries ignored: %s..%s", gotFrom, gotTo)
	}

	// Legacy params without milliseconds still use the node's local day.
	gotFrom, gotTo, err = parseRange(protocol.DigestParams{From: "2026-12-05", To: "2026-12-05"})
	if err != nil {
		t.Fatal(err)
	}
	if !gotFrom.Equal(start) {
		t.Fatalf("legacy start = %s, want %s", gotFrom, start)
	}
	if want := start.Add(24*time.Hour - time.Millisecond); !gotTo.Equal(want) {
		t.Fatalf("legacy end = %s, want %s", gotTo, want)
	}
}
