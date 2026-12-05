package node

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"neutrino/internal/config"
	"neutrino/internal/protocol"
)

func TestSessionManagerWithFakeClaude(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	base := t.TempDir()
	sock, err := os.MkdirTemp("/tmp", "neu-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	_ = os.MkdirAll(project, 0o755)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	script := filepath.Join(base, "fake-claude")
	body := `#!/bin/sh
uuid=""
while [ $# -gt 0 ]; do
  case "$1" in
    --session-id|--resume) uuid="$2"; shift 2 ;;
    -n|--name|--model|--permission-mode) shift 2 ;;
    *) shift ;;
  esac
done
[ -n "$uuid" ] || uuid="fake"
root="${CLAUDE_CONFIG_DIR:-$HOME/.claude}"
dir="$root/projects/fake-$uuid"
mkdir -p "$dir"
file="$dir/$uuid.jsonl"
cwd=$(pwd)
printf '%s\n' '{"type":"assistant","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"2026-12-05T10:00:00Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"fake ready"}]}}' > "$file"
echo "fake ready in $cwd"
while IFS= read -r line; do
  printf '%s\n' '{"type":"user","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"2026-12-05T10:00:01Z","uuid":"u1","message":{"role":"user","content":"hello"}}' >> "$file"
  printf '%s\n' '{"type":"assistant","sessionId":"'"$uuid"'","cwd":"'"$cwd"'","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"收到"}]}}' >> "$file"
  echo "got prompt"
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0",
		AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = exec.Command("tmux", "kill-server").Run()
	}()
	info, err := m.Create(protocol.CreateSessionParams{Cwd: project, Title: "test", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if !info.Live || info.Status != protocol.StatusRunning {
		t.Fatalf("session not live: %+v", info)
	}
	var msgs []protocol.Message
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		msgs, _ = m.Messages(info.ID, 50)
		if len(msgs) >= 2 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(msgs) < 2 {
		t.Fatalf("expected transcript messages, got %d", len(msgs))
	}
	pane, err := m.Pane(info.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pane.Text == "" {
		t.Fatal("pane is empty")
	}
	var out bytes.Buffer
	var mu sync.Mutex
	term, err := m.Attach(info.ID, 100, 30, func(b []byte) error {
		mu.Lock()
		out.Write(b)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatalf("attach: %v", err)
	}
	time.Sleep(500 * time.Millisecond)
	term.Close()
	mu.Lock()
	attached := out.String()
	mu.Unlock()
	if !bytes.Contains([]byte(attached), []byte("fake")) && !bytes.Contains([]byte(attached), []byte("ready")) {
		t.Fatalf("terminal did not receive pane output: %q", attached)
	}
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range list {
		if s.ID == info.ID && s.Live {
			found = true
		}
	}
	if !found {
		t.Fatalf("session not in list: %+v", list)
	}
	if err := m.Stop(info.ID); err != nil {
		t.Fatal(err)
	}
	info, ok := m.SessionInfo(info.ID)
	if !ok || info.Live {
		t.Fatalf("session still live after stop: %+v", info)
	}
}

func TestParseOptions(t *testing.T) {
	text := "Do you want to proceed?\n❯ 1. Yes\n  2. Yes, and don't ask again\n  3. No\n"
	opts := parseOptions(text)
	if len(opts) != 3 {
		t.Fatalf("expected 3 options, got %+v", opts)
	}
	if opts[0].Key != "1" || opts[1].Key != "2" || opts[2].Key != "3" {
		t.Fatalf("bad keys: %+v", opts)
	}
	if opts[1].Label != "Yes, and don't ask again" {
		t.Fatalf("bad label: %+v", opts)
	}
	if len(parseOptions("no options here")) != 0 {
		t.Fatal("unexpected options")
	}
}
