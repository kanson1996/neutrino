package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root, id string) string {
	t.Helper()
	dir := filepath.Join(root, "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	lines := []string{
		`{"type":"user","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"修复导出接口的权限校验，并补测试。"}}`,
		`{"type":"assistant","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a1","apiBlockIndex":0,"message":{"id":"m1","role":"assistant","content":[{"type":"thinking","thinking":"先看代码"}]}}`,
		`{"type":"assistant","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","apiBlockIndex":1,"message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"我先检查现有实现。"}]}}`,
		`{"type":"assistant","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:03Z","uuid":"a3","apiBlockIndex":2,"message":{"id":"m1","role":"assistant","content":[{"type":"tool_use","id":"tool-1","name":"Bash","input":{"command":"go test ./..."}}]}}`,
		`{"type":"user","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:04Z","uuid":"u2","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"tool-1","content":[{"type":"text","text":"ok  demo  0.2s"}],"is_error":false}]}}`,
		`{"type":"ai-title","sessionId":"` + id + `","aiTitle":"导出权限校验"}`,
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestParseFile(t *testing.T) {
	root := t.TempDir()
	path := writeFixture(t, root, "sess-1")
	s, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Meta.ID != "sess-1" || s.Meta.Cwd != "/work/demo" {
		t.Fatalf("bad meta: %+v", s.Meta)
	}
	if s.Meta.Title != "导出权限校验" {
		t.Fatalf("bad title: %q", s.Meta.Title)
	}
	if len(s.Messages) < 4 {
		t.Fatalf("expected messages, got %d", len(s.Messages))
	}
	var sawTool, sawResult bool
	for _, m := range s.Messages {
		for _, b := range m.Blocks {
			if b.Type == "tool_use" && b.Name == "Bash" {
				sawTool = true
			}
			if b.Type == "tool_result" && b.ToolID == "tool-1" && b.Content == "ok  demo  0.2s" {
				sawResult = true
			}
		}
	}
	if !sawTool || !sawResult {
		t.Fatalf("tool blocks missing: %+v", s.Messages)
	}
	if s.Meta.FirstUser == "" || s.Meta.LastAssistant == "" {
		t.Fatalf("summary fields missing: %+v", s.Meta)
	}
}

func TestScanAndFind(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "sess-2")
	metas, err := ScanSessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 || metas[0].ID != "sess-2" {
		t.Fatalf("unexpected metas: %+v", metas)
	}
	path, err := FindByID(root, "sess-2")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "sess-2.jsonl" {
		t.Fatalf("unexpected path: %s", path)
	}
	if _, err := FindByID(root, "missing"); err == nil {
		t.Fatal("missing session found")
	}
}

func TestFindByIDMatchesOrphanedTranscript(t *testing.T) {
	root := t.TempDir()
	id := "sess-orphan"
	dir := filepath.Join(root, "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := id + ".orphaned-1796021322670-a0df527c.jsonl"
	body := `{"type":"user","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"之前的问题"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	path, err := FindByID(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != name {
		t.Fatalf("found %q, want %q", filepath.Base(path), name)
	}
	metas, err := ScanSessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 || metas[0].ID != id {
		t.Fatalf("unexpected metas: %+v", metas)
	}
}

// TestFindByIDPrefersTranscriptWithConversation covers the state Claude leaves
// behind on shutdown: a tiny metadata-only <id>.jsonl next to the orphaned
// transcript that actually holds the conversation. Picking the stub makes the
// history and --resume look empty.
func TestFindByIDPrefersTranscriptWithConversation(t *testing.T) {
	root := t.TempDir()
	id := "sess-mixed"
	dir := filepath.Join(root, "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	canonical := filepath.Join(dir, id+".jsonl")
	orphaned := filepath.Join(dir, id+".orphaned-1796021322670-a0df527c.jsonl")
	stub := `{"type":"last-prompt","lastPrompt":"旧问题","sessionId":"` + id + `"}` + "\n"
	conversation := `{"type":"user","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"真正的问题"}}` + "\n"

	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Metadata stub on the canonical name, conversation in the orphaned file.
	write(canonical, stub)
	write(orphaned, conversation)
	path, err := FindByID(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if path != orphaned {
		t.Fatalf("FindByID = %q, want orphaned conversation file", filepath.Base(path))
	}
	metas, err := ScanSessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 || metas[0].ID != id || metas[0].Path != orphaned {
		t.Fatalf("ScanSessions should keep only the conversation file, got %+v", metas)
	}

	// Canonical conversation with a stale orphaned stub: canonical wins.
	write(canonical, conversation)
	write(orphaned, stub)
	path, err = FindByID(root, id)
	if err != nil {
		t.Fatal(err)
	}
	if path != canonical {
		t.Fatalf("FindByID = %q, want canonical conversation file", filepath.Base(path))
	}
	metas, err = ScanSessions(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(metas) != 1 || metas[0].ID != id || metas[0].Path != canonical {
		t.Fatalf("ScanSessions should keep only the canonical file, got %+v", metas)
	}
}

func TestParseUnicodeAndToolResultString(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "projects", "x")
	_ = os.MkdirAll(dir, 0o755)
	path := filepath.Join(dir, "zh.jsonl")
	content := `{"type":"user","sessionId":"zh","cwd":"/tmp","timestamp":"2026-12-05T10:00:00Z","message":{"role":"user","content":"你好，世界"}}` + "\n"
	content += `{"type":"user","sessionId":"zh","timestamp":"2026-12-05T10:00:01Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t","content":"纯文本输出","is_error":true}]}}` + "\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := ParseFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Meta.FirstUser != "你好，世界" {
		t.Fatalf("unicode lost: %q", s.Meta.FirstUser)
	}
	if len(s.Messages) != 2 || s.Messages[1].Blocks[0].IsError != true {
		t.Fatalf("unexpected messages: %+v", s.Messages)
	}
}

func TestFindByIDRejectsTraversal(t *testing.T) {
	root := t.TempDir()
	for _, id := range []string{"../secret", "a/b", "..", ""} {
		if _, err := FindByID(root, id); err == nil {
			t.Fatalf("accepted unsafe id %q", id)
		}
	}
}

func TestParseMetaFileReadsHeadAndTail(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "projects", "big")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "big-id.jsonl")
	var b strings.Builder
	b.WriteString(`{"type":"user","sessionId":"big-id","cwd":"/work/big","timestamp":"2026-12-05T10:00:00Z","message":{"role":"user","content":"开头问题"}}` + "\n")
	// Force the tail scan window past the start of the file.
	b.WriteString(`{"type":"assistant","sessionId":"big-id","cwd":"/work/big","timestamp":"2026-12-05T10:00:01Z","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"`)
	b.WriteString(strings.Repeat("x", 600*1024))
	b.WriteString(`"}]}}` + "\n")
	b.WriteString(`{"type":"ai-title","sessionId":"big-id","aiTitle":"尾部标题"}` + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := ParseMetaFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != "big-id" || m.Cwd != "/work/big" || m.Title != "尾部标题" || m.FirstUser != "开头问题" {
		t.Fatalf("bad meta: %+v", m)
	}
}
