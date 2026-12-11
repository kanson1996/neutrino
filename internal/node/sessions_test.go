package node

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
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
echo '⏵⏵ auto mode on (shift+tab to cycle)'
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
	t.Cleanup(func() { _ = m.Close() })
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

func TestStartupDialogDetection(t *testing.T) {
	dialog := "❯ No, exit\n  Yes, I trust this folder\nEnter to confirm · Esc to cancel\n"
	if !startupDialogVisible(dialog) {
		t.Fatal("trust dialog was not detected")
	}
	for _, localized := range []string{
		"❯ 否，退出\n  是，信任此文件夹\n回车确认 · Esc 取消",
		"このフォルダを信頼しますか\nEnter で確認 · Esc でキャンセル",
		"¿Confiar en esta carpeta?\nEnter para confirmar · Esc para cancelar",
	} {
		if !startupDialogVisible(localized) {
			t.Fatalf("localized trust dialog was not detected: %q", localized)
		}
	}
	if startupDialogVisible("working on it\n") {
		t.Fatal("unknown screen was treated as a dialog")
	}
	ready := "❯ Try \"fix typecheck errors\"\n⏵⏵ auto mode on (shift+tab to cycle)\n"
	if startupDialogVisible(ready) {
		t.Fatal("ready screen was mistaken for a dialog")
	}
	if !claudeReady(ready) {
		t.Fatal("ready screen was not recognized")
	}
	resumed := "❯ \n⏵⏵ auto mode on (shift+tab to cycle)\n"
	if !claudeReady(resumed) {
		t.Fatal("resumed TUI was not recognized as ready")
	}
}

// TestCreateDoesNotTypeIntoTrustDialog reproduces the folder-trust prompt:
// sending the initial prompt at startup used to press Enter on the default
// "No, exit" option and kill the session.
func TestCreateDoesNotTypeIntoTrustDialog(t *testing.T) {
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
	project := filepath.Join(base, "project")
	_ = os.MkdirAll(project, 0o755)
	logPath := filepath.Join(base, "input.log")
	script := filepath.Join(base, "fake-claude")
	body := fmt.Sprintf(`#!/bin/sh
uuid=""
while [ $# -gt 0 ]; do
  case "$1" in
    --session-id|--resume) uuid="$2"; shift 2 ;;
    -n|--name|--model|--permission-mode) shift 2 ;;
    *) shift ;;
  esac
done
echo "Yes, I trust this folder"
echo "Enter to confirm · Esc to cancel"
while IFS= read -r line; do
  echo "$line" >> %q
  if [ "$line" = "trust now" ]; then
    i=0
    while [ $i -lt 120 ]; do echo; i=$((i+1)); done
    echo 'Try "fix typecheck errors"'
  fi
done
`, logPath)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: filepath.Join(base, "claude"),
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()

	info, err := m.Create(protocol.CreateSessionParams{Cwd: project, Title: "trust", Prompt: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if b, err := os.ReadFile(logPath); err == nil && strings.Contains(string(b), "hello") {
		t.Fatalf("initial prompt was typed into the trust dialog: %q", b)
	}
	cur, _ := m.SessionInfo(info.ID)
	if cur.Status != protocol.StatusWaiting {
		t.Fatalf("status = %q, want waiting", cur.Status)
	}

	if err := m.Input(info.ID, protocol.InputParams{Text: "trust now"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(logPath); err == nil && strings.Contains(string(b), "hello") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	b, _ := os.ReadFile(logPath)
	t.Fatalf("prompt was not sent after the dialog cleared; input log: %q", b)
}

// writeFakeTranscript creates the .jsonl file Claude would have written for a
// session, so resume has something to load.
func writeFakeTranscript(t *testing.T, claudeDir, id, cwd, text string) string {
	t.Helper()
	dir := filepath.Join(claudeDir, "projects", "fake-project")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"type":"user","sessionId":%q,"cwd":%q,"timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":%q}}
{"type":"assistant","sessionId":%q,"cwd":%q,"timestamp":"2026-12-05T10:00:01Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"收到"}]}}
`, id, cwd, text, id, cwd)
	path := filepath.Join(dir, id+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResumeWithoutTranscript(t *testing.T) {
	base := t.TempDir()
	m, err := NewManager(&config.NodeConfig{
		DataDir: filepath.Join(base, "data"), ClaudeDir: filepath.Join(base, "claude"),
		ClaudeBin: "/bin/false", TmuxBin: "tmux", AllowedRoots: []string{base},
	})
	if err != nil {
		t.Fatal(err)
	}
	m.SetLang("zh")
	t.Cleanup(func() { _ = m.Close() })
	_, err = m.Resume("00000000-0000-4000-8000-000000000000")
	if err == nil || !strings.Contains(err.Error(), "没有对话记录") {
		t.Fatalf("expected a missing-transcript error, got %v", err)
	}
}

func TestResumeStartsWithFakeClaude(t *testing.T) {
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
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "11111111-1111-4111-8111-111111111111"
	writeFakeTranscript(t, claudeDir, id, project, "历史消息")
	logPath := filepath.Join(base, "input.log")
	script := filepath.Join(base, "fake-claude")
	body := fmt.Sprintf(`#!/bin/sh
echo '⏵⏵ auto mode on (shift+tab to cycle)'
while IFS= read -r line; do
  echo "$line" >> %q
done
`, logPath)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()

	info, err := m.Resume(id)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Live || !info.Resumable {
		t.Fatalf("resume result = %+v", info)
	}
	msgs, err := m.Messages(id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0].Blocks[0].Text, "历史消息") {
		t.Fatalf("history was not loaded: %+v", msgs)
	}
	if err := m.Input(id, protocol.InputParams{Text: "next"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(logPath); err == nil && strings.Contains(string(b), "next") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "next") {
		t.Fatalf("input did not reach the resumed session: %q", b)
	}
	if err := m.Stop(id); err != nil {
		t.Fatal(err)
	}
	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range list {
		if s.ID == id && s.Resumable && !s.Live {
			found = true
		}
	}
	if !found {
		t.Fatalf("stopped session should still be resumable: %+v", list)
	}
}

// TestResumeRestoresOrphanedTranscript covers sessions whose transcript Claude
// renamed to <id>.orphaned-<epoch>-<hash>.jsonl. Claude's --resume only looks
// for <id>.jsonl, so Resume must put the file back under the canonical name.
func TestResumeRestoresOrphanedTranscript(t *testing.T) {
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
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "33333333-3333-4333-8333-333333333333"
	canonical := writeFakeTranscript(t, claudeDir, id, project, "旧会话历史")
	orphaned := filepath.Join(filepath.Dir(canonical), id+".orphaned-1796021322670-a0df527c.jsonl")
	if err := os.Rename(canonical, orphaned); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "fake-claude")
	body := "#!/bin/sh\necho '⏵⏵ auto mode on (shift+tab to cycle)'\nwhile IFS= read -r line; do :; done\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()

	info, err := m.Resume(id)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Live {
		t.Fatalf("resume result = %+v", info)
	}
	if _, err := os.Stat(canonical); err != nil {
		t.Fatalf("orphaned transcript was not restored to %s: %v", filepath.Base(canonical), err)
	}
	if _, err := os.Stat(orphaned); !os.IsNotExist(err) {
		t.Fatalf("orphaned file still exists after resume: %v", err)
	}
	msgs, err := m.Messages(id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0].Blocks[0].Text, "旧会话历史") {
		t.Fatalf("history was not loaded: %+v", msgs)
	}
	if err := m.Stop(id); err != nil {
		t.Fatal(err)
	}
}

// TestResumeRestoresOrphanedTranscriptOverMetadataStub covers the state found
// in the wild: Claude's shutdown leaves a tiny metadata-only <id>.jsonl behind
// while the real conversation sits in <id>.orphaned-*.jsonl. Resume must back
// up the stub, restore the conversation, and continue from it.
func TestResumeRestoresOrphanedTranscriptOverMetadataStub(t *testing.T) {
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
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "44444444-4444-4444-8444-444444444444"
	canonical := writeFakeTranscript(t, claudeDir, id, project, "被 stub 遮蔽的历史")
	orphaned := filepath.Join(filepath.Dir(canonical), id+".orphaned-1796021322670-a0df527c.jsonl")
	if err := os.Rename(canonical, orphaned); err != nil {
		t.Fatal(err)
	}
	stub := fmt.Sprintf(`{"type":"last-prompt","lastPrompt":"标题","sessionId":%q}`+"\n", id)
	if err := os.WriteFile(canonical, []byte(stub), 0o644); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "fake-claude")
	body := "#!/bin/sh\necho '⏵⏵ auto mode on (shift+tab to cycle)'\nwhile IFS= read -r line; do :; done\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()

	list, err := m.List()
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, s := range list {
		if s.ID == id {
			seen++
			if !s.Resumable {
				t.Fatalf("mixed transcript session is not resumable: %+v", s)
			}
		}
	}
	if seen != 1 {
		t.Fatalf("mixed transcript session listed %d times, want 1: %+v", seen, list)
	}

	if _, err := m.Resume(id); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(canonical)
	if err != nil {
		t.Fatalf("canonical transcript missing after resume: %v", err)
	}
	if !strings.Contains(string(data), "被 stub 遮蔽的历史") {
		t.Fatalf("canonical transcript does not hold the conversation: %q", data)
	}
	if _, err := os.Stat(orphaned); !os.IsNotExist(err) {
		t.Fatalf("orphaned file still exists after resume: %v", err)
	}
	backups, _ := filepath.Glob(filepath.Join(filepath.Dir(canonical), id+".meta-*.bak"))
	if len(backups) != 1 {
		t.Fatalf("metadata stub was not backed up: %v", backups)
	}
	msgs, err := m.Messages(id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0].Blocks[0].Text, "被 stub 遮蔽的历史") {
		t.Fatalf("history was not loaded: %+v", msgs)
	}
	if err := m.Stop(id); err != nil {
		t.Fatal(err)
	}
}

func TestResumeReportsEarlyExit(t *testing.T) {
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
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "22222222-2222-4222-8222-222222222222"
	writeFakeTranscript(t, claudeDir, id, project, "历史消息")
	script := filepath.Join(base, "fake-claude")
	body := "#!/bin/sh\necho 'No conversation found with session ID'\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: claudeDir,
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.SetLang("zh")
	t.Cleanup(func() { _ = m.Close() })
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()

	_, err = m.Resume(id)
	if err == nil || !strings.Contains(err.Error(), "立即退出") {
		t.Fatalf("expected an early-exit error, got %v", err)
	}
	if m.tmux.HasSession(tmuxName(id)) {
		t.Fatal("failed resume left a tmux session behind")
	}
}
