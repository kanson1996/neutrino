package node

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestInstallHooksMergeAndUninstall(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	existing := `{"theme":"dark","hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo user-hook"}]}]}}`
	if err := os.WriteFile(settings, []byte(existing), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, "node.json")
	path, changed, err := InstallHooks("/usr/local/bin/neu", cfgPath, settings)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || path != settings {
		t.Fatalf("unexpected install result: %q %v", path, changed)
	}
	b, _ := os.ReadFile(settings)
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	if root["theme"] != "dark" {
		t.Fatal("existing setting lost")
	}
	hooks := root["hooks"].(map[string]any)
	for _, event := range hookEvents {
		groups, ok := hooks[event].([]any)
		if !ok || !hasHookMarker(groups) {
			t.Fatalf("hook missing for %s: %+v", event, hooks[event])
		}
	}
	// Existing Stop hook must survive.
	stopGroups := hooks["Stop"].([]any)
	if len(stopGroups) < 2 {
		t.Fatalf("existing stop hook was replaced: %+v", stopGroups)
	}
	_, changed, err = InstallHooks("/usr/local/bin/neu", cfgPath, settings)
	if err != nil || changed {
		t.Fatalf("second install should be idempotent: %v %v", changed, err)
	}
	changed, err = UninstallHooks(settings)
	if err != nil || !changed {
		t.Fatalf("uninstall: %v %v", changed, err)
	}
	b, _ = os.ReadFile(settings)
	if err := json.Unmarshal(b, &root); err != nil {
		t.Fatal(err)
	}
	if root["theme"] != "dark" {
		t.Fatal("existing setting lost after uninstall")
	}
	hooks = root["hooks"].(map[string]any)
	stopGroups, _ = hooks["Stop"].([]any)
	if len(stopGroups) != 1 {
		t.Fatalf("existing stop hook not preserved: %+v", stopGroups)
	}
}

func TestHandleHookNotification(t *testing.T) {
	cfg := &config.NodeConfig{
		NodeID: "node1", Name: "cloud-01",
		DataDir: t.TempDir(), ClaudeDir: t.TempDir(),
		TmuxBin: "tmux", HookListen: "127.0.0.1:0",
	}
	m, err := NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	m.SetLang("zh")
	note := m.HandleHook(HookInput{
		HookEventName: "Notification", SessionID: "s1",
		Message: "Claude needs your permission to use Bash",
	})
	if note == nil {
		t.Fatal("expected notification")
	}
	if note.Kind != "permission" || note.Title != "需要你的确认" || note.NodeName != "cloud-01" {
		t.Fatalf("unexpected note: %+v", note)
	}
	if m.getOverlay("s1") != protocol.StatusWaiting {
		t.Fatalf("status overlay not set: %q", m.getOverlay("s1"))
	}
	if n := m.HandleHook(HookInput{HookEventName: "Stop", SessionID: "s1"}); n == nil || n.Kind != "done" {
		t.Fatalf("stop notification: %+v", n)
	}
	if n := m.HandleHook(HookInput{HookEventName: "SessionStart", SessionID: "s1"}); n != nil {
		t.Fatalf("session start should not notify: %+v", n)
	}
	if !looksLikePermission("Do you approve this?") || looksLikePermission("done now") {
		t.Fatal("permission detection wrong")
	}
}

func TestListenHookUnix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hook.sock")
	ln, err := listenHook("unix:" + path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("socket mode = %o", st.Mode().Perm())
	}
}
