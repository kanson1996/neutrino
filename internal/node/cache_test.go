package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/config"
)

func writeNodeTranscript(t *testing.T, claudeDir, id string, lines ...string) string {
	t.Helper()
	dir := filepath.Join(claudeDir, "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendNodeTranscript(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(line + "\n"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func testNodeManager(t *testing.T, claudeDir string) *Manager {
	t.Helper()
	cfg := &config.NodeConfig{
		NodeID: "node1", Name: "cloud-01",
		DataDir: t.TempDir(), ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0",
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestManagerMessagesUsesIncrementalTranscriptCache(t *testing.T) {
	claudeDir := t.TempDir()
	path := writeNodeTranscript(t, claudeDir, "sess-cache",
		`{"type":"user","sessionId":"sess-cache","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"first"}}`,
		`{"type":"assistant","sessionId":"sess-cache","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
	)
	m := testNodeManager(t, claudeDir)
	msgs, err := m.Messages("sess-cache", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("initial messages = %d", len(msgs))
	}
	if got := m.LastAssistantText("sess-cache"); got != "hello" {
		t.Fatalf("LastAssistantText = %q", got)
	}

	appendNodeTranscript(t, path, `{"type":"assistant","sessionId":"sess-cache","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"second"}]}}`)
	msgs, err = m.Messages("sess-cache", 200)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 || msgs[2].Blocks[0].Text != "second" {
		t.Fatalf("appended message missing: %+v", msgs)
	}
	if got := m.LastAssistantText("sess-cache"); got != "second" {
		t.Fatalf("LastAssistantText after append = %q", got)
	}
	limited, err := m.Messages("sess-cache", 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 || limited[0].Blocks[0].Text != "second" {
		t.Fatalf("limit contract broken: %+v", limited)
	}
}
