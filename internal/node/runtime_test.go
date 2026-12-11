package node

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestNotificationDropCounter(t *testing.T) {
	base := t.TempDir()
	n, err := New(&config.NodeConfig{
		NodeID: "n1", Name: "test", DataDir: filepath.Join(base, "data"),
		ClaudeDir: filepath.Join(base, "claude"), ClaudeBin: "/bin/false",
		TmuxBin: "tmux", HookListen: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = n.mgr.Close() }()
	n.events = make(chan *protocol.Envelope, 1)

	n.enqueueNotification(&protocol.Notification{ID: "first"})
	if got := n.notifyDropped.Load(); got != 0 {
		t.Fatalf("normal send counted as drop: %d", got)
	}
	for i := 0; i < 5; i++ {
		n.enqueueNotification(&protocol.Notification{ID: "overflow"})
	}
	if got := n.notifyDropped.Load(); got != 5 {
		t.Fatalf("dropped = %d, want 5", got)
	}
	if got := n.metrics().NotifyDropped; got != 5 {
		t.Fatalf("metrics.NotifyDropped = %d, want 5", got)
	}
}

func TestNextBackoff(t *testing.T) {
	cases := []struct {
		name      string
		current   time.Duration
		connected time.Duration
		want      time.Duration
	}{
		{"first failure doubles", time.Second, 0, 2 * time.Second},
		{"consecutive failures double", 8 * time.Second, 0, 16 * time.Second},
		{"capped", 20 * time.Second, 0, maxReconnectBackoff},
		{"already capped", maxReconnectBackoff, 0, maxReconnectBackoff},
		{"stable connection resets", 16 * time.Second, stableConnectionTime, minReconnectBackoff},
		{"longer than stable resets", time.Second, 10 * time.Minute, minReconnectBackoff},
		{"short-lived connection does not reset", time.Second, stableConnectionTime - time.Second, 2 * time.Second},
	}
	for _, tc := range cases {
		if got := nextBackoff(tc.current, tc.connected, stableConnectionTime); got != tc.want {
			t.Fatalf("%s: nextBackoff(%s, %s) = %s, want %s", tc.name, tc.current, tc.connected, got, tc.want)
		}
	}
}
