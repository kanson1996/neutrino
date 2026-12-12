package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/protocol"
)

type nodeConn struct {
	id       string
	ws       *websocket.Conn
	writeMu  sync.Mutex
	pending  map[string]chan *protocol.Envelope
	lastSeen time.Time
	hello    protocol.NodeHello
}

func (c *nodeConn) write(ctx context.Context, env *protocol.Envelope) error {
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return c.ws.Write(ctx, websocket.MessageText, b)
}

const (
	defaultNodePingInterval = 20 * time.Second
	defaultNodePingTimeout  = 10 * time.Second
	defaultNodeOfflineAfter = 60 * time.Second
)

type Registry struct {
	mu           sync.Mutex
	conns        map[string]*nodeConn
	onEvent      func(nodeID string, env *protocol.Envelope)
	onTerm       func(nodeID string, env *protocol.Envelope)
	onHello      func(nodeID string, hello protocol.NodeHello)
	onOffline    func(nodeID string)
	pingInterval time.Duration
	pingTimeout  time.Duration
	offlineAfter time.Duration
}

func NewRegistry() *Registry {
	return &Registry{
		conns:        map[string]*nodeConn{},
		pingInterval: defaultNodePingInterval,
		pingTimeout:  defaultNodePingTimeout,
		offlineAfter: defaultNodeOfflineAfter,
	}
}

func (r *Registry) Online(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.onlineLocked(r.conns[id])
}

func (r *Registry) onlineLocked(c *nodeConn) bool {
	if c == nil {
		return false
	}
	ttl := r.offlineAfter
	if ttl <= 0 {
		ttl = defaultNodeOfflineAfter
	}
	return time.Since(c.lastSeen) <= ttl
}

func (r *Registry) LastSeen(id string) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.conns[id]; ok {
		return c.lastSeen.UnixMilli()
	}
	return 0
}

func (r *Registry) Hello(id string) (protocol.NodeHello, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, ok := r.conns[id]
	if !ok {
		return protocol.NodeHello{}, false
	}
	return c.hello, true
}

func (r *Registry) Serve(ctx context.Context, nodeID string, ws *websocket.Conn) {
	c := &nodeConn{id: nodeID, ws: ws, pending: map[string]chan *protocol.Envelope{}, lastSeen: time.Now()}
	r.mu.Lock()
	old := r.conns[nodeID]
	// Install the replacement before closing the old connection so its read
	// loop sees current=false and does not run the offline cleanup twice.
	r.conns[nodeID] = c
	r.mu.Unlock()
	if old != nil {
		// CloseNow rather than Close: the old Serve goroutine owns the read
		// lock, so a graceful close handshake could block for seconds.
		_ = old.ws.CloseNow()
		// The node restarted or recovered its network. Terminals the browser
		// opened against the old connection no longer exist on the node, so
		// close them instead of leaving the browser with a frozen terminal.
		if r.onOffline != nil {
			r.onOffline(nodeID)
		}
	}
	defer func() {
		r.mu.Lock()
		current := r.conns[nodeID] == c
		if current {
			delete(r.conns, nodeID)
		}
		for _, ch := range c.pending {
			select {
			case ch <- &protocol.Envelope{Type: "response", Error: "node disconnected"}:
			default:
			}
		}
		r.mu.Unlock()
		_ = ws.Close(websocket.StatusNormalClosure, "bye")
		if current && r.onOffline != nil {
			r.onOffline(nodeID)
		}
	}()

	pingCtx, stopPing := context.WithCancel(ctx)
	defer stopPing()
	go r.keepAlive(pingCtx, c)

	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		r.mu.Lock()
		c.lastSeen = time.Now()
		r.mu.Unlock()
		switch env.Type {
		case "hello":
			var h protocol.NodeHello
			if json.Unmarshal(env.Data, &h) == nil {
				r.mu.Lock()
				c.hello = h
				r.mu.Unlock()
				if r.onHello != nil {
					r.onHello(nodeID, h)
				}
			}
		case "heartbeat":
			var m protocol.Metrics
			if json.Unmarshal(env.Data, &m) == nil && r.onHello != nil {
				r.mu.Lock()
				h := c.hello
				r.mu.Unlock()
				h.Metrics = m
				if r.onHello != nil {
					r.onHello(nodeID, h)
				}
			}
		case "response":
			r.mu.Lock()
			ch := c.pending[env.ID]
			delete(c.pending, env.ID)
			r.mu.Unlock()
			if ch != nil {
				ch <- &env
			}
		case "event":
			if r.onEvent != nil {
				r.onEvent(nodeID, &env)
			}
		case "terminal_data", "terminal_error", "terminal_closed":
			if r.onTerm != nil {
				r.onTerm(nodeID, &env)
			}
		}
	}
}

// keepAlive pings the node so a half-open TCP connection is detected even
// when the node cannot send application heartbeats. Ping requires a concurrent
// reader, which Serve provides for the lifetime of the connection.
func (r *Registry) keepAlive(ctx context.Context, c *nodeConn) {
	if r.pingInterval <= 0 {
		return
	}
	ticker := time.NewTicker(r.pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		timeout := r.pingTimeout
		if timeout <= 0 {
			timeout = defaultNodePingTimeout
		}
		pingCtx, cancel := context.WithTimeout(ctx, timeout)
		err := c.ws.Ping(pingCtx)
		cancel()
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// Closing the socket unblocks Serve's Read; its defer removes the
			// connection and invokes onOffline (terminal cleanup included).
			_ = c.ws.CloseNow()
			return
		}
		r.mu.Lock()
		if r.conns[c.id] == c {
			c.lastSeen = time.Now()
		}
		r.mu.Unlock()
	}
}

// NodeOfflineError reports that a node has no live connection. Callers use the
// type to localize the message for the requesting user.
type NodeOfflineError struct{ NodeID string }

func (e *NodeOfflineError) Error() string { return fmt.Sprintf("node %s is offline", e.NodeID) }

func (r *Registry) Call(ctx context.Context, nodeID, method, sessionID string, params any, out any) error {
	r.mu.Lock()
	c := r.conns[nodeID]
	online := r.onlineLocked(c)
	r.mu.Unlock()
	if !online {
		return &NodeOfflineError{NodeID: nodeID}
	}
	var raw json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		raw = b
	}
	id := auth.RandomToken(9)
	ch := make(chan *protocol.Envelope, 1)
	r.mu.Lock()
	c.pending[id] = ch
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(c.pending, id)
		r.mu.Unlock()
	}()
	req := &protocol.Envelope{Type: "request", ID: id, Method: method, SessionID: sessionID, Params: raw}
	wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := c.write(wctx, req); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case resp := <-ch:
		if resp == nil {
			return fmt.Errorf("empty response")
		}
		if resp.Error != "" {
			return fmt.Errorf("%s", resp.Error)
		}
		if out != nil && len(resp.Result) > 0 {
			if err := json.Unmarshal(resp.Result, out); err != nil {
				return err
			}
		}
		return nil
	}
}

func (r *Registry) Send(nodeID string, env *protocol.Envelope) error {
	r.mu.Lock()
	c := r.conns[nodeID]
	online := r.onlineLocked(c)
	r.mu.Unlock()
	if !online {
		return &NodeOfflineError{NodeID: nodeID}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return c.write(ctx, env)
}

func (r *Registry) IDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, 0, len(r.conns))
	for id := range r.conns {
		out = append(out, id)
	}
	return out
}

func (r *Registry) SetHandlers(onEvent func(string, *protocol.Envelope), onTerm func(string, *protocol.Envelope), onHello func(string, protocol.NodeHello)) {
	r.onEvent = onEvent
	r.onTerm = onTerm
	r.onHello = onHello
}

func (r *Registry) SetOffline(fn func(string)) { r.onOffline = fn }
