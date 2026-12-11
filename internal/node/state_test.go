package node

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
)

func openTestState(t *testing.T) (*stateStore, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state.json")
	s, err := openState(path)
	if err != nil {
		t.Fatal(err)
	}
	s.delay = 20 * time.Millisecond
	return s, path
}

func readStateFile(t *testing.T, path string) stateFile {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var f stateFile
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

func stateSession(id, status string, at time.Time) sessionState {
	return sessionState{ID: id, Tmux: "neu-" + id, LastStatus: status, LastEventAt: at.UnixMilli()}
}

func TestStateDebouncesWrites(t *testing.T) {
	s, path := openTestState(t)
	now := time.Now()
	for i := 0; i < 100; i++ {
		id := fmt.Sprintf("s%03d", i)
		_ = s.put(stateSession(id, "running", now))
	}
	deadline := time.Now().Add(3 * time.Second)
	for s.saveCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(80 * time.Millisecond)
	if s.saveCount() == 0 {
		t.Fatal("debounced write never ran")
	}
	if n := s.saveCount(); n > 5 {
		t.Fatalf("100 puts caused %d full state writes", n)
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	f := readStateFile(t, path)
	if len(f.Sessions) != 100 {
		t.Fatalf("flushed state has %d sessions, want 100", len(f.Sessions))
	}
}

func TestStateFlushPersistsCompleteContent(t *testing.T) {
	s, path := openTestState(t)
	now := time.Now()
	for i := 0; i < 3; i++ {
		id := fmt.Sprintf("f%d", i)
		if err := s.put(stateSession(id, "waiting", now)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	saves := s.saveCount()
	f := readStateFile(t, path)
	if len(f.Sessions) != 3 {
		t.Fatalf("flushed state has %d sessions", len(f.Sessions))
	}
	for i := 0; i < 3; i++ {
		st, ok := f.Sessions[fmt.Sprintf("f%d", i)]
		if !ok || st.LastStatus != "waiting" {
			t.Fatalf("session f%d missing or wrong: %+v", i, st)
		}
	}
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	if n := s.saveCount(); n != saves {
		t.Fatalf("clean flush wrote again: %d -> %d", saves, n)
	}
}

func TestStateSaveFailureKeepsDataAndIsRetryable(t *testing.T) {
	s, path := openTestState(t)
	s.delay = time.Hour
	_ = s.put(stateSession("retry", "running", time.Now()))
	bad := filepath.Join(t.TempDir(), "missing", "state.json")
	s.path = bad
	if err := s.flush(); err == nil {
		t.Fatal("flush into a missing directory should fail")
	}
	s.path = path
	if err := s.flush(); err != nil {
		t.Fatalf("flush after fixing the path: %v", err)
	}
	if _, ok := readStateFile(t, path).Sessions["retry"]; !ok {
		t.Fatal("state update was lost after a failed save")
	}
}

func TestStatePrunesOldEndedSessionsOnOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	now := time.Now()
	old := now.Add(-8 * 24 * time.Hour)
	f := stateFile{Sessions: map[string]sessionState{}}
	for id, status := range map[string]string{
		"old-ended": protocol.StatusEnded, "old-offline": protocol.StatusOffline,
		"old-failed": protocol.StatusFailed,
	} {
		f.Sessions[id] = stateSession(id, status, old)
	}
	for _, status := range []string{"running", "waiting", "idle"} {
		f.Sessions["old-"+status] = stateSession("old-"+status, status, old)
	}
	f.Sessions["fresh-ended"] = stateSession("fresh-ended", protocol.StatusEnded, now)
	b, _ := json.Marshal(f)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := openState(path)
	if err != nil {
		t.Fatal(err)
	}
	got := readStateFile(t, path).Sessions
	for _, id := range []string{"old-ended", "old-offline", "old-failed"} {
		if _, ok := got[id]; ok {
			t.Fatalf("%s should have been pruned", id)
		}
	}
	for _, id := range []string{"old-running", "old-waiting", "old-idle", "fresh-ended"} {
		if _, ok := got[id]; !ok {
			t.Fatalf("%s should have been kept: %+v", id, got)
		}
	}

	// Cleanup also runs before a debounced save.
	_ = s.put(stateSession("late-old-ended", protocol.StatusEnded, old))
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	if _, ok := readStateFile(t, path).Sessions["late-old-ended"]; ok {
		t.Fatal("old ended entry was persisted instead of pruned")
	}
}

func TestStatePrunesToCapAndKeepsLiveSessions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	now := time.Now()
	f := stateFile{Sessions: map[string]sessionState{}}
	// 506 ended entries, all inside the retention window.
	for i := 0; i < 506; i++ {
		id := fmt.Sprintf("ended-%03d", i)
		f.Sessions[id] = stateSession(id, protocol.StatusEnded, now.Add(-time.Duration(i)*time.Minute))
	}
	// Old but live entries must survive the cap.
	for i := 0; i < 6; i++ {
		id := fmt.Sprintf("live-%d", i)
		f.Sessions[id] = stateSession(id, "running", now.Add(-9*24*time.Hour))
	}
	b, _ := json.Marshal(f)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := openState(path); err != nil {
		t.Fatal(err)
	}
	got := readStateFile(t, path).Sessions
	if len(got) != stateMaxSessions {
		t.Fatalf("state has %d sessions, want cap %d", len(got), stateMaxSessions)
	}
	if _, ok := got["ended-000"]; !ok {
		t.Fatal("newest ended session was evicted")
	}
	if _, ok := got["ended-505"]; ok {
		t.Fatal("oldest ended session was not evicted")
	}
	for i := 0; i < 6; i++ {
		if _, ok := got[fmt.Sprintf("live-%d", i)]; !ok {
			t.Fatalf("live session %d was evicted by the cap", i)
		}
	}
}

func TestStateConcurrentPutsAndClose(t *testing.T) {
	s, path := openTestState(t)
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			id := fmt.Sprintf("c%02d", i)
			_ = s.put(stateSession(id, "running", time.Now()))
		}(i)
	}
	wg.Wait()
	if err := s.close(); err != nil {
		t.Fatal(err)
	}
	if got := len(readStateFile(t, path).Sessions); got != 50 {
		t.Fatalf("close persisted %d sessions, want 50", got)
	}
}
