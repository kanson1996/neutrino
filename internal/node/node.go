package node

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

type Node struct {
	cfg  *config.NodeConfig
	mgr  *Manager
	hook *http.Server

	claudeVer string

	hubMu sync.RWMutex
	hub   *hubConn

	events chan *protocol.Envelope

	termMu    sync.Mutex
	terminals map[string]*Terminal

	upgrading     atomic.Bool
	notifyDropped atomic.Uint64
}

const (
	notifyDropLogEvery   = 100
	stableConnectionTime = 60 * time.Second
	minReconnectBackoff  = time.Second
	maxReconnectBackoff  = 30 * time.Second
)

type hubConn struct {
	ws      *websocket.Conn
	writeMu sync.Mutex
}

func (c *hubConn) write(ctx context.Context, env *protocol.Envelope) error {
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.ws.Write(ctx, websocket.MessageText, b)
}

func New(cfg *config.NodeConfig) (*Node, error) {
	mgr, err := NewManager(cfg)
	if err != nil {
		return nil, err
	}
	n := &Node{
		cfg: cfg, mgr: mgr, claudeVer: commandVersion(cfg.ClaudeBin),
		events:    make(chan *protocol.Envelope, 128),
		terminals: map[string]*Terminal{},
	}
	mgr.SetNotifier(n.enqueueNotification)
	return n, nil
}

func (n *Node) Run(ctx context.Context) error {
	defer func() { _ = n.mgr.Close() }()
	ln, err := listenHook(n.cfg.HookListen)
	if err != nil {
		return fmt.Errorf("hook listener %s: %w", n.cfg.HookListen, err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hook", n.handleHookHTTP)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	n.hook = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := n.hook.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("hook server: %v", err)
		}
	}()
	defer n.hook.Shutdown(context.Background())

	go n.eventLoop(ctx)

	backoff := minReconnectBackoff
	for {
		if ctx.Err() != nil {
			return nil
		}
		started := time.Now()
		if err := n.runHub(ctx); err != nil {
			log.Printf("hub connection: %v", err)
		}
		n.clearHub()
		connectedFor := time.Since(started)
		if connectedFor >= stableConnectionTime {
			// A long-lived connection that drops should reconnect promptly;
			// only a run of short-lived failures backs off exponentially.
			backoff = minReconnectBackoff
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
		backoff = nextBackoff(backoff, connectedFor, stableConnectionTime)
	}
}

// nextBackoff computes the delay before the following attempt. A stable
// connection resets to the minimum; consecutive failures double up to the cap.
func nextBackoff(current, connectedFor, stableAfter time.Duration) time.Duration {
	if connectedFor >= stableAfter {
		return minReconnectBackoff
	}
	if current < minReconnectBackoff {
		current = minReconnectBackoff
	}
	current *= 2
	if current > maxReconnectBackoff {
		current = maxReconnectBackoff
	}
	return current
}

func (n *Node) handleHookHTTP(w http.ResponseWriter, r *http.Request) {
	if n.cfg.HookToken != "" {
		got := r.Header.Get("X-Neu-Hook-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(n.cfg.HookToken)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}
	var h HookInput
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(&h); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if note := n.mgr.HandleHook(h); note != nil {
		n.enqueueNotification(note)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"ok":true}`))
}

// enqueueNotification is the single path for notifications heading to the hub.
// The queue is bounded and deliberately drops rather than blocking hook calls,
// but drops are counted and logged (first and every notifyDropLogEvery) so they
// are visible in metrics instead of vanishing.
func (n *Node) enqueueNotification(note *protocol.Notification) {
	if note == nil {
		return
	}
	raw, err := json.Marshal(note)
	if err != nil {
		log.Printf("marshal notification %s: %v", note.ID, err)
		return
	}
	select {
	case n.events <- &protocol.Envelope{Type: "event", Event: "notification", Data: raw}:
	default:
		dropped := n.notifyDropped.Add(1)
		if dropped == 1 || dropped%notifyDropLogEvery == 0 {
			log.Printf("notification queue full; dropped %d notifications so far (last %s)", dropped, note.ID)
		}
	}
}

func (n *Node) eventLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case env := <-n.events:
			if env == nil {
				continue
			}
			deadline := time.Now().Add(30 * time.Second)
			for time.Now().Before(deadline) && ctx.Err() == nil {
				hub := n.getHub()
				if hub != nil {
					wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
					err := hub.write(wctx, env)
					cancel()
					if err == nil {
						break
					}
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(300 * time.Millisecond):
				}
			}
		}
	}
}

func (n *Node) runHub(ctx context.Context) error {
	u, err := url.Parse(n.cfg.HubURL)
	if err != nil {
		return err
	}
	switch u.Scheme {
	case "https":
		u.Scheme = "wss"
	case "http":
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/ws/node"
	dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	ws, _, err := websocket.Dial(dialCtx, u.String(), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + n.cfg.Token}},
	})
	if err != nil {
		return err
	}
	ws.SetReadLimit(64 << 20)
	hc := &hubConn{ws: ws}
	n.setHub(hc)
	defer n.clearHub()
	defer ws.Close(websocket.StatusNormalClosure, "bye")
	defer n.closeAllTerminals()

	metrics := n.metrics()
	hello := protocol.NodeHello{
		NodeID: n.cfg.NodeID, Name: n.cfg.Name, Hostname: metrics.Hostname,
		OS: metrics.OS, Arch: metrics.Arch, Version: protocol.Version,
		AutoUpdate: n.cfg.AutoUpdate, Metrics: metrics,
	}
	raw, _ := json.Marshal(hello)
	if err := hc.write(ctx, &protocol.Envelope{Type: "hello", Data: raw}); err != nil {
		return err
	}

	hbCtx, hbCancel := context.WithCancel(ctx)
	defer hbCancel()
	go n.heartbeat(hbCtx, hc)

	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return err
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		switch env.Type {
		case "request":
			go n.handleRequest(ctx, hc, &env)
		case "terminal_open":
			n.openTerminal(ctx, hc, env.Stream, env.SessionID, env.Cols, env.Rows)
		case "terminal_input":
			n.withTerminal(env.Stream, func(t *Terminal) { _ = t.Write(env.Payload) })
		case "terminal_resize":
			n.withTerminal(env.Stream, func(t *Terminal) { t.Resize(env.Cols, env.Rows) })
		case "terminal_close":
			n.closeTerminal(env.Stream)
		case "update":
			n.handleUpdatePush(&env)
		case "lang":
			n.mgr.SetLang(env.Lang)
		}
	}
}

func (n *Node) heartbeat(ctx context.Context, hc *hubConn) {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m := n.metrics()
			raw, _ := json.Marshal(m)
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			_ = hc.write(wctx, &protocol.Envelope{Type: "heartbeat", Data: raw})
			cancel()
		}
	}
}

func (n *Node) handleRequest(ctx context.Context, hc *hubConn, env *protocol.Envelope) {
	var result any
	var err error
	switch env.Method {
	case protocol.MethodListSessions:
		result, err = n.mgr.List()
	case protocol.MethodCreateSession:
		var p protocol.CreateSessionParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.mgr.Create(p)
		}
	case protocol.MethodResumeSession:
		var p struct {
			SessionID string `json:"session_id"`
		}
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.mgr.Resume(p.SessionID)
		}
	case protocol.MethodMessages:
		var p protocol.MessagesParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.mgr.Messages(env.SessionID, p.Limit)
		}
	case protocol.MethodInput:
		var p protocol.InputParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			err = n.mgr.Input(env.SessionID, p)
			result = map[string]bool{"ok": err == nil}
		}
	case protocol.MethodKey:
		var p protocol.KeyParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			err = n.mgr.Key(env.SessionID, p)
			result = map[string]bool{"ok": err == nil}
		}
	case protocol.MethodStop:
		err = n.mgr.Stop(env.SessionID)
		result = map[string]bool{"ok": err == nil}
	case protocol.MethodPane:
		result, err = n.mgr.Pane(env.SessionID)
	case protocol.MethodDigest:
		var p protocol.DigestParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.mgr.Digest(ctx, p)
		}
	case protocol.MethodReport:
		var p protocol.ReportParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.mgr.Report(p)
		}
	case protocol.MethodUpgrade:
		var p protocol.UpgradeParams
		if err = json.Unmarshal(env.Params, &p); err == nil {
			result, err = n.Upgrade(p)
		}
	case protocol.MethodMetrics:
		result = n.metrics()
	case protocol.MethodPing:
		result = "pong"
	default:
		err = fmt.Errorf("unknown method %q", env.Method)
	}
	resp := &protocol.Envelope{Type: "response", ID: env.ID}
	if err != nil {
		resp.Error = err.Error()
	} else if result != nil {
		raw, mErr := json.Marshal(result)
		if mErr != nil {
			resp.Error = mErr.Error()
		} else {
			resp.Result = raw
		}
	}
	wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if werr := hc.write(wctx, resp); werr != nil {
		log.Printf("write response: %v", werr)
	}
}

func (n *Node) openTerminal(ctx context.Context, hc *hubConn, stream, sessionID string, cols, rows int) {
	term, err := n.mgr.Attach(sessionID, cols, rows, func(data []byte) error {
		wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return hc.write(wctx, &protocol.Envelope{Type: "terminal_data", Stream: stream, Payload: data})
	})
	if err != nil {
		_ = hc.write(ctx, &protocol.Envelope{Type: "terminal_error", Stream: stream, Error: err.Error()})
		return
	}
	n.termMu.Lock()
	n.terminals[stream] = term
	n.termMu.Unlock()
	go func() {
		<-term.Done()
		n.closeTerminal(stream)
		wctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = hc.write(wctx, &protocol.Envelope{Type: "terminal_closed", Stream: stream})
	}()
}

func (n *Node) withTerminal(stream string, fn func(*Terminal)) {
	n.termMu.Lock()
	t := n.terminals[stream]
	n.termMu.Unlock()
	if t != nil {
		fn(t)
	}
}

func (n *Node) closeTerminal(stream string) {
	n.termMu.Lock()
	t := n.terminals[stream]
	delete(n.terminals, stream)
	n.termMu.Unlock()
	if t != nil {
		t.Close()
	}
}

func (n *Node) closeAllTerminals() {
	n.termMu.Lock()
	ts := n.terminals
	n.terminals = map[string]*Terminal{}
	n.termMu.Unlock()
	for _, t := range ts {
		t.Close()
	}
}

func (n *Node) setHub(h *hubConn) {
	n.hubMu.Lock()
	n.hub = h
	n.hubMu.Unlock()
}

func (n *Node) getHub() *hubConn {
	n.hubMu.RLock()
	defer n.hubMu.RUnlock()
	return n.hub
}

func (n *Node) clearHub() {
	n.hubMu.Lock()
	n.hub = nil
	n.hubMu.Unlock()
}

func (n *Node) sessionCount() int {
	return n.mgr.LiveCount()
}

func (n *Node) metrics() protocol.Metrics {
	m := collectMetrics(n.cfg, n.sessionCount())
	m.ClaudeVer = n.claudeVer
	m.NotifyDropped = n.notifyDropped.Load()
	return m
}

func listenHook(addr string) (net.Listener, error) {
	if strings.HasPrefix(addr, "unix:") {
		path := strings.TrimPrefix(addr, "unix:")
		if path == "" {
			return nil, fmt.Errorf("empty unix socket path")
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		_ = os.Remove(path)
		ln, err := net.Listen("unix", path)
		if err != nil {
			return nil, err
		}
		_ = os.Chmod(path, 0o600)
		return ln, nil
	}
	if addr == "" {
		return nil, fmt.Errorf("empty hook address")
	}
	return net.Listen("tcp", addr)
}
