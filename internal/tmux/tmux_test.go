package tmux

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommandsTimeout(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "fake-tmux")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec sleep 5\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Client{Bin: bin, Timeout: 100 * time.Millisecond}

	start := time.Now()
	if err := c.NewSession("s", dir, "true"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("new-session timeout error = %v", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("new-session did not respect the timeout: %s", elapsed)
	}
	if err := c.SendText("s", "hello"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("send-text timeout error = %v", err)
	}
	if _, err := c.Capture("s", false, 10); err == nil {
		t.Fatal("capture-pane did not time out")
	}
	if _, _, err := c.PaneInfo("s"); err == nil {
		t.Fatal("list-panes did not time out")
	}
	if c.HasSession("s") {
		t.Fatal("has-session reported a live session after timing out")
	}
}

// shortTmuxTmp isolates tmux on a short socket path; t.TempDir() can exceed the
// Unix socket path limit on macOS.
func shortTmuxTmp(t *testing.T) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "neu-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMUX_TMPDIR", dir)
}

func TestListSessionsNoServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	shortTmuxTmp(t)
	names, err := New("tmux").ListSessions()
	if err != nil {
		t.Fatalf("no server should be an empty list, got %v", err)
	}
	if len(names) != 0 {
		t.Fatalf("unexpected sessions: %v", names)
	}
}

func TestListSessionsReturnsNames(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	shortTmuxTmp(t)
	c := New("tmux")
	if err := c.NewSession("neu-list-test", t.TempDir(), "sleep 60"); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = exec.Command("tmux", "kill-server").Run() }()
	names, err := c.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, name := range names {
		if name == "neu-list-test" {
			found = true
		}
	}
	if !found {
		t.Fatalf("session missing from list: %v", names)
	}
}

func TestListSessionsMissingBinary(t *testing.T) {
	c := New(filepath.Join(t.TempDir(), "missing-tmux"))
	if _, err := c.ListSessions(); err == nil {
		t.Fatal("expected an error for a missing tmux binary")
	}
}
