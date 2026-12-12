package node

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/tmux"
)

func requireTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux is not installed")
	}
	sock, err := os.MkdirTemp("/tmp", "neu-tmux-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sock) })
	t.Setenv("TMUX_TMPDIR", sock)
	t.Cleanup(func() { _ = exec.Command("tmux", "kill-server").Run() })
}

func fakeNodeManager(t *testing.T, base, script string) *Manager {
	t.Helper()
	m, err := NewManager(&config.NodeConfig{
		HubURL: "http://unused", NodeID: "test-node", Name: "test",
		DataDir: filepath.Join(base, "data"), ClaudeBin: script, ClaudeDir: filepath.Join(base, "claude"),
		TmuxBin: "tmux", HookListen: "127.0.0.1:0", AllowedRoots: []string{base},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func writeScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// TestWaitPromptReadyWaitsForExplicitReady covers the removed "2 seconds must
// be enough" fallback: a slow render is not a reason to type into a screen we
// cannot recognize.
func TestWaitPromptReadyWaitsForExplicitReady(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, `#!/bin/sh
echo 'starting up...'
sleep 2.8
echo 'Try "hello"'
while IFS= read -r line; do :; done
`)
	m := fakeNodeManager(t, base, script)
	info, err := m.Create(protocol.CreateSessionParams{Cwd: project, Title: "delayed"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := m.waitPromptReady(info.ID, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 2600*time.Millisecond {
		t.Fatalf("prompt was declared ready after %s, before the ready screen appeared", elapsed)
	}
}

func TestCreatePromptTimeoutNotifiesWithoutSending(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(base, "input.log")
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, `#!/bin/sh
echo 'starting up...'
while IFS= read -r line; do
  echo "$line" >> "$(dirname "$0")/input.log"
done
`)
	m := fakeNodeManager(t, base, script)
	m.SetLang("zh")
	m.promptReadyTimeout = 400 * time.Millisecond
	notes := make(chan *protocol.Notification, 1)
	m.SetNotifier(func(n *protocol.Notification) { notes <- n })

	if _, err := m.Create(protocol.CreateSessionParams{Cwd: project, Title: "quiet", Prompt: "hello"}); err != nil {
		t.Fatal(err)
	}
	select {
	case note := <-notes:
		if note.Kind != "warning" || !strings.Contains(note.Title, "终端未就绪") {
			t.Fatalf("unexpected notification: %+v", note)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("prompt-readiness timeout was not reported")
	}
	time.Sleep(300 * time.Millisecond)
	if b, err := os.ReadFile(logPath); err == nil && strings.Contains(string(b), "hello") {
		t.Fatalf("prompt was typed into an unrecognized screen: %q", b)
	}
}

func TestResumeWaitsForDelayedTUI(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "66666666-6666-4666-8666-666666666666"
	writeFakeTranscript(t, claudeDir, id, project, "历史消息")
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, `#!/bin/sh
echo 'loading conversation...'
sleep 2.8
echo '⏵⏵ auto mode on (shift+tab to cycle)'
while IFS= read -r line; do :; done
`)
	m := fakeNodeManager(t, base, script)
	m.resumeReadyTimeout = 10 * time.Second

	start := time.Now()
	info, err := m.Resume(id)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Live {
		t.Fatalf("resume result = %+v", info)
	}
	if elapsed := time.Since(start); elapsed < 2600*time.Millisecond {
		t.Fatalf("resume declared success after %s, before the TUI was ready", elapsed)
	}
}

func TestResumeTimesOutWithoutReadyScreen(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "77777777-7777-4777-8777-777777777777"
	writeFakeTranscript(t, claudeDir, id, project, "历史消息")
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, `#!/bin/sh
echo 'unrecognized screen'
while IFS= read -r line; do :; done
`)
	m := fakeNodeManager(t, base, script)
	m.SetLang("zh")
	m.resumeReadyTimeout = 400 * time.Millisecond

	_, err := m.Resume(id)
	if err == nil || !strings.Contains(err.Error(), "终端未就绪") {
		t.Fatalf("expected a clear readiness timeout, got %v", err)
	}
	st, ok := m.state.get(id)
	if !ok {
		t.Fatal("failed resume lost its state entry")
	}
	if m.tmux.HasSession(st.Tmux) {
		t.Fatal("failed resume left a tmux session behind")
	}
}

func TestCreateTmuxRetriesNameCollision(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, "#!/bin/sh\nsleep 60\n")
	m := fakeNodeManager(t, base, script)

	id := "55555555-5555-4555-8555-555555555555"
	short := tmuxName(id)
	tc := tmux.New("tmux")
	if err := tc.NewSession(short, t.TempDir(), "sleep 60"); err != nil {
		t.Fatal(err)
	}
	name, err := m.createTmux(id, t.TempDir(), "sleep 60")
	if err != nil {
		t.Fatal(err)
	}
	if name == short {
		t.Fatal("collision did not force a longer tmux name")
	}
	if !tc.HasSession(name) || !tc.HasSession(short) {
		t.Fatalf("expected both the unrelated and the new session, got %q", name)
	}
}

func TestCreateTmuxPrefersExistingStateName(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, "#!/bin/sh\nsleep 60\n")
	m := fakeNodeManager(t, base, script)

	id := "88888888-8888-4888-8888-888888888888"
	if err := m.state.put(sessionState{ID: id, Tmux: "neu-custom-name"}); err != nil {
		t.Fatal(err)
	}
	name, err := m.createTmux(id, t.TempDir(), "sleep 60")
	if err != nil {
		t.Fatal(err)
	}
	if name != "neu-custom-name" {
		t.Fatalf("state tmux name was not preferred: %q", name)
	}
}

func TestConcurrentResumeCreatesOneTerminal(t *testing.T) {
	requireTmux(t)
	base := t.TempDir()
	claudeDir := filepath.Join(base, "claude")
	project := filepath.Join(base, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	id := "99999999-9999-4999-8999-999999999999"
	writeFakeTranscript(t, claudeDir, id, project, "并发历史")
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, `#!/bin/sh
echo '⏵⏵ auto mode on (shift+tab to cycle)'
while IFS= read -r line; do :; done
`)
	m := fakeNodeManager(t, base, script)
	m.resumeReadyTimeout = 10 * time.Second

	const workers = 10
	var wg sync.WaitGroup
	errs := make([]error, workers)
	infos := make([]protocol.SessionInfo, workers)
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			infos[i], errs[i] = m.Resume(id)
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("resume %d: %v", i, err)
		}
		if infos[i].ID != id || !infos[i].Live {
			t.Fatalf("resume %d returned %+v", i, infos[i])
		}
	}
	names, err := m.tmux.ListSessions()
	if err != nil {
		t.Fatal(err)
	}
	prefix := tmuxName(id)
	count := 0
	for _, name := range names {
		if strings.HasPrefix(name, prefix) {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("concurrent resumes created %d tmux sessions: %v", count, names)
	}
	msgs, err := m.Messages(id, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 || !strings.Contains(msgs[0].Blocks[0].Text, "并发历史") {
		t.Fatalf("transcript was damaged: %+v", msgs)
	}
}

func TestResumeLockIsPerSession(t *testing.T) {
	base := t.TempDir()
	script := filepath.Join(base, "fake-claude")
	writeScript(t, script, "#!/bin/sh\nsleep 60\n")
	m := fakeNodeManager(t, base, script)
	idA := "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	idB := "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"

	unlockA := m.lockResume(idA)
	acquiredB := make(chan struct{})
	go func() {
		unlock := m.lockResume(idB)
		close(acquiredB)
		unlock()
	}()
	select {
	case <-acquiredB:
	case <-time.After(time.Second):
		t.Fatal("different session ids blocked each other")
	}

	blockedA := make(chan struct{})
	go func() {
		unlock := m.lockResume(idA)
		close(blockedA)
		unlock()
	}()
	select {
	case <-blockedA:
		t.Fatal("same session id was not serialized")
	case <-time.After(150 * time.Millisecond):
	}
	unlockA()
	select {
	case <-blockedA:
	case <-time.After(time.Second):
		t.Fatal("waiter was not released after unlock")
	}
}
