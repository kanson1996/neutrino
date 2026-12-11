package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

type streamRegistry struct {
	mu      sync.Mutex
	streams map[string]*clientStream
}

type clientStream struct {
	id     string
	nodeID string
	ws     *websocket.Conn
	mu     sync.Mutex
	once   sync.Once
}

func newStreamRegistry() *streamRegistry {
	return &streamRegistry{streams: map[string]*clientStream{}}
}

func (r *streamRegistry) add(s *clientStream) {
	r.mu.Lock()
	r.streams[s.id] = s
	r.mu.Unlock()
}

func (r *streamRegistry) get(id string) *clientStream {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.streams[id]
}

func (r *streamRegistry) remove(id string) *clientStream {
	r.mu.Lock()
	s := r.streams[id]
	delete(r.streams, id)
	r.mu.Unlock()
	return s
}

func (s *clientStream) write(ctx context.Context, env *protocol.Envelope) error {
	b, err := json.Marshal(env)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ws.Write(ctx, websocket.MessageText, b)
}

func (s *clientStream) close() {
	s.once.Do(func() { _ = s.ws.Close(websocket.StatusNormalClosure, "closed") })
}

func (r *streamRegistry) closeNode(nodeID string) {
	r.mu.Lock()
	var closed []*clientStream
	for id, s := range r.streams {
		if s.nodeID == nodeID {
			closed = append(closed, s)
			delete(r.streams, id)
		}
	}
	r.mu.Unlock()
	for _, s := range closed {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = s.write(ctx, &protocol.Envelope{Type: "terminal_error", Stream: s.id, Error: "node disconnected"})
		cancel()
		s.close()
	}
}

func (r *streamRegistry) handleFromNode(nodeID string, env *protocol.Envelope) {
	s := r.get(env.Stream)
	if s == nil || s.nodeID != nodeID {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = s.write(ctx, env)
	cancel()
	if env.Type == "terminal_error" || env.Type == "terminal_closed" {
		r.remove(env.Stream)
		s.close()
	}
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	if _, ok := s.currentUser(r); !ok {
		http.Error(w, i18n.T(lang, "hub.err.login_required"), http.StatusUnauthorized)
		return
	}
	if !s.sameOrigin(r) {
		http.Error(w, i18n.T(lang, "hub.err.origin_not_allowed"), http.StatusForbidden)
		return
	}
	nodeID := r.URL.Query().Get("node")
	sessionID := r.URL.Query().Get("session")
	if nodeID == "" || sessionID == "" {
		http.Error(w, i18n.T(lang, "hub.err.node_and_session_required"), http.StatusBadRequest)
		return
	}
	if _, err := s.st.GetNode(nodeID); err != nil {
		http.Error(w, i18n.T(lang, "hub.err.node_not_found"), http.StatusNotFound)
		return
	}
	if !s.reg.Online(nodeID) {
		http.Error(w, i18n.T(lang, "hub.err.node_is_offline"), http.StatusConflict)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	ws.SetReadLimit(4 << 20)
	streamID := auth.RandomToken(9)
	cs := &clientStream{id: streamID, nodeID: nodeID, ws: ws}
	s.streams.add(cs)
	defer func() {
		s.streams.remove(streamID)
		_ = s.reg.Send(nodeID, &protocol.Envelope{Type: "terminal_close", Stream: streamID})
		cs.close()
	}()

	if err := s.reg.Send(nodeID, &protocol.Envelope{
		Type: "terminal_open", Stream: streamID, SessionID: sessionID, Cols: 100, Rows: 30,
	}); err != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = cs.write(ctx, &protocol.Envelope{Type: "terminal_error", Stream: streamID, Error: nodeError(lang, err)})
		cancel()
		return
	}

	for {
		_, data, err := ws.Read(r.Context())
		if err != nil {
			return
		}
		var msg protocol.TerminalClientMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			continue
		}
		switch msg.Type {
		case "input":
			if len(msg.Payload) > 0 {
				_ = s.reg.Send(nodeID, &protocol.Envelope{Type: "terminal_input", Stream: streamID, Payload: msg.Payload})
			}
		case "resize":
			_ = s.reg.Send(nodeID, &protocol.Envelope{Type: "terminal_resize", Stream: streamID, Cols: msg.Cols, Rows: msg.Rows})
		}
	}
}
