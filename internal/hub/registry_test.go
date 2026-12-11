package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/protocol"
)

// wsPair returns the server side of an accepted WebSocket and its peer. The
// peer deliberately never reads unless a test does so.
func wsPair(t *testing.T) (serverConn, peerConn *websocket.Conn) {
	t.Helper()
	accepted := make(chan *websocket.Conn, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			t.Errorf("accept websocket: %v", err)
			return
		}
		accepted <- ws
	}))
	t.Cleanup(ts.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	peer, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	var server *websocket.Conn
	select {
	case server = <-accepted:
	case <-ctx.Done():
		peer.CloseNow()
		t.Fatal("timed out waiting for websocket accept")
	}
	t.Cleanup(func() {
		server.CloseNow()
		peer.CloseNow()
	})
	return server, peer
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestRegistryPingTimeoutMarksOffline(t *testing.T) {
	reg := NewRegistry()
	reg.pingInterval = 30 * time.Millisecond
	reg.pingTimeout = 30 * time.Millisecond
	reg.offlineAfter = 200 * time.Millisecond
	offline := make(chan string, 1)
	reg.SetOffline(func(id string) { offline <- id })

	serverSide, _ := wsPair(t) // peer never reads, so it cannot answer pings
	done := make(chan struct{})
	go func() {
		reg.Serve(context.Background(), "node-1", serverSide)
		close(done)
	}()
	waitFor(t, "node online", func() bool { return reg.Online("node-1") })

	select {
	case id := <-offline:
		if id != "node-1" {
			t.Fatalf("offline callback for %q", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ping timeout did not mark the node offline")
	}
	if reg.Online("node-1") {
		t.Fatal("node still reported online after ping timeout")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after ping timeout")
	}
}

func TestRegistryOnlineRequiresFreshLastSeen(t *testing.T) {
	reg := NewRegistry()
	reg.conns["stale"] = &nodeConn{id: "stale", lastSeen: time.Now().Add(-2 * reg.offlineAfter)}
	if reg.Online("stale") {
		t.Fatal("stale connection reported online")
	}
	reg.conns["fresh"] = &nodeConn{id: "fresh", lastSeen: time.Now()}
	if !reg.Online("fresh") {
		t.Fatal("fresh connection reported offline")
	}
}

func TestRegistryReplacementClosesTerminalStreams(t *testing.T) {
	reg := NewRegistry()
	streams := newStreamRegistry()
	reg.SetOffline(streams.closeNode)

	first, _ := wsPair(t)
	firstDone := make(chan struct{})
	go func() {
		reg.Serve(context.Background(), "node-1", first)
		close(firstDone)
	}()
	waitFor(t, "first connection", func() bool { return reg.Online("node-1") })

	browserServer, browserPeer := wsPair(t)
	streams.add(&clientStream{id: "stream-1", nodeID: "node-1", ws: browserServer})

	second, _ := wsPair(t)
	secondDone := make(chan struct{})
	go func() {
		reg.Serve(context.Background(), "node-1", second)
		close(secondDone)
	}()
	waitFor(t, "replacement connection", func() bool {
		reg.mu.Lock()
		defer reg.mu.Unlock()
		return reg.conns["node-1"] != nil && reg.conns["node-1"].ws == second
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, data, err := browserPeer.Read(ctx)
	if err != nil {
		t.Fatalf("browser did not receive a close event: %v", err)
	}
	var env protocol.Envelope
	if err := json.Unmarshal(data, &env); err != nil {
		t.Fatal(err)
	}
	if env.Type != "terminal_error" || env.Stream != "stream-1" {
		t.Fatalf("unexpected browser event: %+v", env)
	}
	if streams.get("stream-1") != nil {
		t.Fatal("terminal stream was not removed")
	}
	if !reg.Online("node-1") {
		t.Fatal("replacement connection should be online")
	}
	select {
	case <-firstDone:
	case <-time.After(2 * time.Second):
		t.Fatal("old connection did not close")
	}
	select {
	case <-secondDone:
		t.Fatal("replacement connection unexpectedly closed")
	default:
	}
}
