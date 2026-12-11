package node

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestDigestExtractsFacts(t *testing.T) {
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	dir := filepath.Join(claudeDir, "projects", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Format(time.RFC3339)
	lines := []string{
		fmt.Sprintf(`{"type":"user","sessionId":"s1","cwd":"/work/demo","timestamp":%q,"message":{"role":"user","content":"修复导出权限"}}`, now),
		fmt.Sprintf(`{"type":"assistant","sessionId":"s1","cwd":"/work/demo","timestamp":%q,"uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Edit","input":{"file_path":"/work/demo/export.go"}}]}}`, now),
		fmt.Sprintf(`{"type":"assistant","sessionId":"s1","cwd":"/work/demo","timestamp":%q,"uuid":"a2","message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"t2","name":"Bash","input":{"command":"go test ./..."}}]}}`, now),
		fmt.Sprintf(`{"type":"user","sessionId":"s1","cwd":"/work/demo","timestamp":%q,"uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"FAIL export","is_error":true}]}}`, now),
		fmt.Sprintf(`{"type":"assistant","sessionId":"s1","cwd":"/work/demo","timestamp":%q,"uuid":"a3","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"已修复并补了测试"}]}}`, now),
	}
	if err := os.WriteFile(filepath.Join(dir, "s1.jsonl"), []byte(joinLines(lines)), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(&config.NodeConfig{
		NodeID: "n1", Name: "cloud-01", DataDir: filepath.Join(base, "data"),
		ClaudeDir: claudeDir, TmuxBin: "tmux",
	})
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().Format("2006-01-02")
	d, err := m.Digest(context.Background(), protocol.DigestParams{From: today, To: today})
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Sessions) != 1 {
		t.Fatalf("expected 1 session, got %+v", d)
	}
	s := d.Sessions[0]
	if s.Title != "修复导出权限" || len(s.UserPrompts) != 1 {
		t.Fatalf("bad session: %+v", s)
	}
	if len(s.Files) != 1 || s.Files[0] != "/work/demo/export.go" {
		t.Fatalf("files: %+v", s.Files)
	}
	if len(s.Commands) != 1 || s.Commands[0] != "go test ./..." {
		t.Fatalf("commands: %+v", s.Commands)
	}
	if len(s.Errors) != 1 || len(s.Summaries) == 0 {
		t.Fatalf("errors/summaries: %+v", s)
	}
}

func joinLines(lines []string) string {
	out := ""
	for _, l := range lines {
		out += l + "\n"
	}
	return out
}
