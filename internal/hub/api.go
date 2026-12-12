package hub

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

func (s *Server) handleSummary(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	nodes := s.summaries(ctx)
	recent := make([]protocol.SessionInfo, 0)
	for _, n := range nodes {
		recent = append(recent, n.Sessions...)
	}
	sort.Slice(recent, func(i, j int) bool { return recent[i].LastActive > recent[j].LastActive })
	if len(recent) > 5 {
		recent = recent[:5]
	}
	writeJSON(w, http.StatusOK, protocol.SummaryResponse{Nodes: nodes, Recent: recent, ServerTime: protocol.NowMillis()})
}

func (s *Server) handleNodes(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, map[string]any{"nodes": s.summaries(ctx)})
}

func (s *Server) summaries(ctx context.Context) []protocol.NodeSummary {
	records, err := s.st.ListNodes()
	if err != nil {
		return []protocol.NodeSummary{}
	}
	out := make([]protocol.NodeSummary, len(records))
	var wg sync.WaitGroup
	for i := range records {
		rec := records[i]
		wg.Add(1)
		go func(idx int, rec store.NodeRecord) {
			defer wg.Done()
			sessions, _ := s.sessionsForNode(ctx, rec.ID)
			online := s.reg.Online(rec.ID)
			metrics := rec.Metrics
			if h, ok := s.reg.Hello(rec.ID); ok {
				metrics = h.Metrics
			}
			lastSeen := rec.LastSeen
			if t := s.reg.LastSeen(rec.ID); t > lastSeen {
				lastSeen = t
			}
			counts := map[string]int{}
			for _, sess := range sessions {
				counts[sess.Status]++
			}
			out[idx] = protocol.NodeSummary{
				ID: rec.ID, Name: rec.Name, Hostname: rec.Hostname, OS: rec.OS,
				Arch: rec.Arch, Version: rec.Version, Online: online,
				LastSeen: lastSeen, Metrics: metrics, Counts: counts, Sessions: sessions,
			}
		}(i, rec)
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) sessionsForNode(ctx context.Context, nodeID string) ([]protocol.SessionInfo, error) {
	online := s.reg.Online(nodeID)
	if online {
		var sessions []protocol.SessionInfo
		err := s.reg.Call(ctx, nodeID, protocol.MethodListSessions, "", nil, &sessions)
		if err == nil {
			for i := range sessions {
				sessions[i].NodeID = nodeID
			}
			// One transaction for the node's whole list: this runs on every
			// sessions poll and used to fsync once per session.
			_ = s.st.PutSessions(sessions)
			sort.Slice(sessions, func(i, j int) bool { return sessions[i].LastActive > sessions[j].LastActive })
			return sessions, nil
		}
	}
	cached, err := s.st.ListSessions(nodeID)
	if err != nil {
		return []protocol.SessionInfo{}, err
	}
	for i := range cached {
		cached[i].NodeID = nodeID
		cached[i].Live = false
		cached[i].Attachable = false
		if online {
			cached[i].Status = protocol.StatusUnknown
		} else {
			cached[i].Status = protocol.StatusOffline
		}
	}
	return cached, nil
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	nodeID := r.URL.Query().Get("node")
	if nodeID == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.node_required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	sessions, err := s.sessionsForNode(ctx, nodeID)
	if err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Node           string `json:"node"`
		Cwd            string `json:"cwd"`
		Title          string `json:"title"`
		Model          string `json:"model"`
		PermissionMode string `json:"permission_mode"`
		Prompt         string `json:"prompt"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	if body.Node == "" || body.Cwd == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.node_and_cwd_required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	var info protocol.SessionInfo
	err := s.reg.Call(ctx, body.Node, protocol.MethodCreateSession, "", protocol.CreateSessionParams{
		Cwd: body.Cwd, Title: body.Title, Model: body.Model,
		PermissionMode: body.PermissionMode, Prompt: body.Prompt,
	}, &info)
	if err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	info.NodeID = body.Node
	_ = s.st.PutSession(info)
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleResume(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	// The node waits up to 30s for Claude's TUI so it can report a trust
	// dialog/timeout to the UI instead of typing into the dialog. Leave room
	// for that wait plus the RPC round-trip.
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	var info protocol.SessionInfo
	err := s.reg.Call(ctx, nodeID, protocol.MethodResumeSession, "", map[string]string{"session_id": id}, &info)
	if err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	info.NodeID = nodeID
	_ = s.st.PutSession(info)
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleMessages(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	limit := 200
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 2000 {
			limit = n
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	var messages []protocol.Message
	err := s.reg.Call(ctx, nodeID, protocol.MethodMessages, id, protocol.MessagesParams{Limit: limit}, &messages)
	if err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": messages})
}

func (s *Server) handleInput(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	var p protocol.InputParams
	if err := decodeJSON(r, &p); err != nil || p.Text == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.text_required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var out map[string]bool
	if err := s.reg.Call(ctx, nodeID, protocol.MethodInput, id, p, &out); err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleKeys(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	var p protocol.KeyParams
	if err := decodeJSON(r, &p); err != nil || p.Key == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.key_required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var out map[string]bool
	if err := s.reg.Call(ctx, nodeID, protocol.MethodKey, id, p, &out); err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	var out map[string]bool
	if err := s.reg.Call(ctx, nodeID, protocol.MethodStop, id, nil, &out); err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handlePane(w http.ResponseWriter, r *http.Request) {
	nodeID, id := r.PathValue("node"), r.PathValue("id")
	lang := s.requestLang(r)
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	var pane protocol.PaneResult
	if err := s.reg.Call(ctx, nodeID, protocol.MethodPane, id, nil, &pane); err != nil {
		writeError(w, http.StatusBadGateway, nodeError(lang, err))
		return
	}
	writeJSON(w, http.StatusOK, pane)
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	notes, err := s.st.ListNotifications(100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	unread, _ := s.st.UnreadCount()
	writeJSON(w, http.StatusOK, map[string]any{"notifications": notes, "unread": unread})
}

func (s *Server) handleReadNotification(w http.ResponseWriter, r *http.Request) {
	if err := s.st.MarkNotificationRead(r.PathValue("id")); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
