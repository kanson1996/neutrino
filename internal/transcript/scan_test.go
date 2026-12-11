package transcript

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseFileHandlesLargeJSONLLine covers real tool output: Claude can append
// one JSONL record well beyond the old 16 MiB scanner limit. Parsing must keep
// the whole record instead of silently stopping at it.
func TestParseFileHandlesLargeJSONLLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	big := strings.Repeat("x", 20<<20)
	line := fmt.Sprintf(
		`{"type":"assistant","sessionId":"big","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":%q}]}}`,
		big)
	if err := os.WriteFile(path, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sess, err := ParseFile(path)
	if err != nil {
		t.Fatalf("20 MiB line was rejected: %v", err)
	}
	if len(sess.Messages) != 1 || sess.Messages[0].Blocks[0].Text != big {
		t.Fatalf("large line was truncated: messages=%d", len(sess.Messages))
	}
}

// TestCacheReportsOverlongLineAndRecovers makes sure a record above the scan
// limit is an error, not EOF: the cache must drop the entry (so the offset does
// not advance) and a later call must parse the file again once it is readable.
func TestCacheReportsOverlongLineAndRecovers(t *testing.T) {
	oldMax := scanMaxBytes
	scanMaxBytes = 64 << 10
	t.Cleanup(func() { scanMaxBytes = oldMax })

	path, _ := cacheFixtures(t, "cache-too-long")
	cache := NewCache(4)
	msgs, err := cache.Messages(path, 0)
	if err != nil || len(msgs) != 2 {
		t.Fatalf("initial parse: %d messages, %v", len(msgs), err)
	}
	if full, offset, size := cache.entryStats(path); full != 1 || offset != size {
		t.Fatalf("unexpected initial cache state: full=%d offset=%d size=%d", full, offset, size)
	}

	// Append a complete (newline-terminated) record that exceeds the limit,
	// followed by a perfectly normal record.
	huge := `{"type":"assistant","sessionId":"cache-too-long","cwd":"/work/demo","timestamp":"2026-12-05T10:00:02Z","uuid":"a2","message":{"id":"m2","role":"assistant","content":[{"type":"text","text":"` +
		strings.Repeat("y", 70<<10) + `"}]}}`
	appendLine(t, path, huge)
	appendLine(t, path, `{"type":"assistant","sessionId":"cache-too-long","cwd":"/work/demo","timestamp":"2026-12-05T10:00:03Z","uuid":"a3","message":{"id":"m3","role":"assistant","content":[{"type":"text","text":"after"}]}}`)

	if _, err := cache.Messages(path, 0); err == nil || !strings.Contains(err.Error(), "scan transcript") {
		t.Fatalf("expected a scan error for the overlong record, got %v", err)
	}
	if err := os.WriteFile(path, []byte(strings.Join([]string{
		`{"type":"user","sessionId":"cache-too-long","cwd":"/work/demo","timestamp":"2026-12-05T10:00:00Z","uuid":"u1","message":{"role":"user","content":"first"}}`,
		`{"type":"assistant","sessionId":"cache-too-long","cwd":"/work/demo","timestamp":"2026-12-05T10:00:01Z","uuid":"a1","message":{"id":"m1","role":"assistant","content":[{"type":"text","text":"hello"}]}}`,
		`{"type":"assistant","sessionId":"cache-too-long","cwd":"/work/demo","timestamp":"2026-12-05T10:00:04Z","uuid":"a4","message":{"id":"m4","role":"assistant","content":[{"type":"text","text":"recovered"}]}}`,
	}, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, err = cache.Messages(path, 0)
	if err != nil {
		t.Fatalf("cache did not recover after the file became readable: %v", err)
	}
	if len(msgs) != 3 || msgs[2].Blocks[0].Text != "recovered" {
		t.Fatalf("unexpected messages after recovery: %+v", msgs)
	}
}
