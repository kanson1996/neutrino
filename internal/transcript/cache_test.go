package transcript

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func cacheFixtures(t *testing.T, id string) (string, []string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+".jsonl")
	lines := []string{
		`{"type":"user","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"first"}}`,
		`{"type":"assistant","sessionId":"` + id + `","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path, lines
}

func appendLine(t *testing.T, path, line string) {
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

func TestCacheIncrementalAppend(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-append")
	cache := NewCache(4)
	msgs, err := cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("first parse got %d messages", len(msgs))
	}
	full, offset, size := cache.entryStats(path)
	if full != 1 || offset != size {
		t.Fatalf("unexpected initial cache state: full=%d offset=%d size=%d", full, offset, size)
	}

	appendLine(t, path, `{"type":"assistant","sessionId":"cache-append","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"world"}]}}`)
	msgs, err = cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 || msgs[2].Blocks[0].Text != "world" {
		t.Fatalf("append not parsed: %+v", msgs)
	}
	full, offset, size = cache.entryStats(path)
	if full != 1 {
		t.Fatalf("append triggered a full reparse (%d)", full)
	}
	if offset != size {
		t.Fatalf("offset did not advance to EOF: offset=%d size=%d", offset, size)
	}
}

func TestCacheRetainsPartialFinalLine(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-partial")
	cache := NewCache(4)
	last := `{"type":"assistant","sessionId":"cache-partial","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"streaming"}]}}`
	half := len(last) / 2
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(last[:half]); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	msgs, err := cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("partial line was parsed: got %d messages", len(msgs))
	}
	if text, _ := cache.LastAssistantText(path); text != "hello" {
		t.Fatalf("partial line leaked into LastAssistantText: %q", text)
	}

	appendLine(t, path, last[half:])
	msgs, err = cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 3 || msgs[2].Blocks[0].Text != "streaming" {
		t.Fatalf("completed line not parsed: %+v", msgs)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("partial-line completion triggered a full reparse (%d)", full)
	}
}

func TestCacheTruncationFallsBackToFullParse(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-truncate")
	cache := NewCache(4)
	if _, err := cache.Messages(path, 0); err != nil {
		t.Fatal(err)
	}
	replacement := `{"type":"user","sessionId":"cache-truncate","cwd":"/work/demo","timestamp":"2026-12-05T10:00:03Z","uuid":"u9","message":{"role":"user","content":"rewritten"}}` + "\n"
	if err := os.WriteFile(path, []byte(replacement), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, err := cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Blocks[0].Text != "rewritten" {
		t.Fatalf("stale cache after truncation: %+v", msgs)
	}
	if full, _, _ := cache.entryStats(path); full != 2 {
		t.Fatalf("truncation did not trigger a full parse (%d)", full)
	}
}

func TestCacheReplacementIsDetectedByFileIdentity(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-replace")
	cache := NewCache(4)
	if _, err := cache.Messages(path, 0); err != nil {
		t.Fatal(err)
	}
	oldInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// Same length, same mtime, different inode: only the file identity can
	// tell that this is a new transcript.
	replacement := strings.Replace(string(old), "first", "FIRST", 1)
	if len(replacement) != len(old) {
		t.Fatalf("replacement length %d != %d", len(replacement), len(old))
	}
	next := path + ".next"
	if err := os.WriteFile(next, []byte(replacement), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(next, oldInfo.ModTime(), oldInfo.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(next, path); err != nil {
		t.Fatal(err)
	}
	msgs, err := cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || msgs[0].Blocks[0].Text != "FIRST" {
		t.Fatalf("stale cache after replacement: %+v", msgs)
	}
	if full, _, _ := cache.entryStats(path); full != 2 {
		t.Fatalf("replacement did not trigger a full parse (%d)", full)
	}
}

func TestCacheMergesStreamingAssistantChunks(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "projects", "-work-demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cache-stream.jsonl")
	first := `{"type":"assistant","sessionId":"cache-stream","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"a1","apiBlockIndex":0,"message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"Hel"}]}}` + "\n"
	if err := os.WriteFile(path, []byte(first), 0o644); err != nil {
		t.Fatal(err)
	}
	cache := NewCache(4)
	msgs, err := cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Blocks[0].Text != "Hel" {
		t.Fatalf("initial chunk: %+v", msgs)
	}
	appendLine(t, path, `{"type":"assistant","sessionId":"cache-stream","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a2","apiBlockIndex":0,"message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"Hello"}]}}`)
	msgs, err = cache.Messages(path, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Blocks[0].Text != "Hello" {
		t.Fatalf("streaming chunk was not merged: %+v", msgs)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("streaming append triggered a full parse (%d)", full)
	}
}

func TestLastAssistantTextSharesCache(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-last")
	cache := NewCache(4)
	if _, err := cache.Messages(path, 0); err != nil {
		t.Fatal(err)
	}
	if text, err := cache.LastAssistantText(path); err != nil || text != "hello" {
		t.Fatalf("LastAssistantText = %q, %v", text, err)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("LastAssistantText reparsed the file (%d)", full)
	}

	appendLine(t, path, `{"type":"assistant","sessionId":"cache-last","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"newest"}]}}`)
	if text, err := cache.LastAssistantText(path); err != nil || text != "newest" {
		t.Fatalf("LastAssistantText after append = %q, %v", text, err)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("LastAssistantText append triggered a full parse (%d)", full)
	}
}

func TestCacheSessionReusesParseAndReturnsSnapshot(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-session")
	cache := NewCache(4)
	sess, err := cache.Session(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(sess.Messages) != 2 || sess.Meta.ID != "cache-session" {
		t.Fatalf("unexpected snapshot: %+v", sess)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("Session did not populate the cache (%d full parses)", full)
	}
	// The snapshot must not alias the cached session.
	sess.Messages[0].Blocks[0].Text = "mutated"
	again, err := cache.Session(path)
	if err != nil {
		t.Fatal(err)
	}
	if again.Messages[0].Blocks[0].Text != "first" {
		t.Fatalf("snapshot mutation leaked into the cache: %q", again.Messages[0].Blocks[0].Text)
	}
	if full, _, _ := cache.entryStats(path); full != 1 {
		t.Fatalf("Session reparsed the file (%d full parses)", full)
	}
}

func TestCacheLimitAndLRU(t *testing.T) {
	pathA, _ := cacheFixtures(t, "cache-a")
	cache := NewCache(1)
	msgs, err := cache.Messages(pathA, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 1 || msgs[0].Blocks[0].Text != "hello" {
		t.Fatalf("limit did not keep the newest message: %+v", msgs)
	}

	pathB, _ := cacheFixtures(t, "cache-b")
	if _, err := cache.Messages(pathB, 0); err != nil {
		t.Fatal(err)
	}
	if len(cache.entries) != 1 {
		t.Fatalf("LRU kept %d entries, want 1", len(cache.entries))
	}
}

func TestCacheConcurrentAccess(t *testing.T) {
	path, _ := cacheFixtures(t, "cache-race")
	cache := NewCache(2)
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			for j := 0; j < 20; j++ {
				if _, err := cache.Messages(path, 200); err != nil {
					t.Error(err)
					return
				}
				if _, err := cache.LastAssistantText(path); err != nil {
					t.Error(err)
					return
				}
			}
		}()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
}
