package hub

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"runtime"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/update"
)

const (
	updateCacheTTL = 30 * time.Minute
	updatePushTTL  = 10 * time.Minute
	maxPushedNodes = 1000
)

type updateState struct {
	mu      sync.Mutex
	latest  update.Status
	err     string
	checked time.Time
	pushed  map[string]time.Time
	// now is injectable so tests can drive TTL/cap behaviour.
	now func() time.Time
}

func newUpdateState() *updateState {
	return &updateState{pushed: map[string]time.Time{}, now: time.Now}
}

func (u *updateState) clock() time.Time {
	if u.now != nil {
		return u.now()
	}
	return time.Now()
}

func (u *updateState) prunePushedLocked(now time.Time) {
	for id, at := range u.pushed {
		if now.Sub(at) >= updatePushTTL {
			delete(u.pushed, id)
		}
	}
}

// status returns the cached release status, refreshing it at most every
// updateCacheTTL (or immediately when force is set). lang is the stored server
// language: the cached error string follows it so all viewers see a consistent
// language regardless of which request triggered the check.
func (u *updateState) status(ctx context.Context, force bool, lang string) (update.Status, error) {
	// Hold the lock across the network call: a self-hosted hub may see many
	// node heartbeats and must not stampede the GitHub API.
	u.mu.Lock()
	defer u.mu.Unlock()
	if !force && !u.checked.IsZero() && time.Since(u.checked) < updateCacheTTL {
		if u.err != "" {
			return u.latest, errString(u.err)
		}
		return u.latest, nil
	}

	client := update.NewClient("")
	client.Lang = lang
	st, err := client.Check(ctx, protocol.Version, protocol.Commit, runtime.GOOS, runtime.GOARCH)
	if st.CheckedAt.IsZero() {
		st = update.Status{Current: protocol.Version, Commit: protocol.Commit, CheckedAt: time.Now()}
	}
	u.latest = st
	u.checked = time.Now()
	if err != nil {
		u.err = err.Error()
	} else {
		u.err = ""
	}
	return st, err
}

type errString string

func (e errString) Error() string { return string(e) }

// markPushed throttles auto-upgrade announcements per node. Expired entries
// are pruned on each call and the map is capped, so a node that is removed or
// renamed cannot leave state behind forever.
func (u *updateState) markPushed(nodeID string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	now := u.clock()
	u.prunePushedLocked(now)
	if now.Sub(u.pushed[nodeID]) < updatePushTTL {
		return false
	}
	// Evict before inserting so the node that just pushed is never the victim
	// (timestamps tie at millisecond resolution and map order is random).
	if len(u.pushed) >= maxPushedNodes {
		var oldestID string
		var oldest time.Time
		for id, at := range u.pushed {
			if oldestID == "" || at.Before(oldest) {
				oldestID, oldest = id, at
			}
		}
		delete(u.pushed, oldestID)
	}
	u.pushed[nodeID] = now
	return true
}

// forgetPushed drops throttling state for a removed node.
func (u *updateState) forgetPushed(nodeID string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.pushed, nodeID)
}

type nodeUpdate struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Version  string `json:"version"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Online   bool   `json:"online"`
	Auto     bool   `json:"auto_update"`
	Update   bool   `json:"update_available"`
	Carried  bool   `json:"binary_available"`
	LastSeen int64  `json:"last_seen"`
}

func (s *Server) handleUpdateStatus(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("refresh") == "1"
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.updates.status(ctx, force, s.Lang())
	records, _ := s.st.ListNodes()
	nodes := make([]nodeUpdate, 0, len(records))
	for _, rec := range records {
		nodes = append(nodes, nodeUpdate{
			ID: rec.ID, Name: rec.Name, Version: rec.Version, OS: rec.OS, Arch: rec.Arch,
			Online: s.reg.Online(rec.ID), Auto: rec.AutoUpdate,
			Update:   st.Latest != "" && update.Newer(st.Latest, rec.Version),
			Carried:  s.carriesBinary(rec.OS, rec.Arch),
			LastSeen: rec.LastSeen,
		})
	}
	resp := map[string]any{"hub": st, "nodes": nodes, "repo": update.Repo()}
	if err != nil {
		resp["error"] = err.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Force bool `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.updates.status(ctx, true, s.Lang())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if update.IsDev(st.Current) && !body.Force {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.update.dev_build", st.Current))
		return
	}
	if !st.Available && !body.Force {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.update.up_to_date", update.DisplayVersion(st.Latest)))
		return
	}
	client := update.NewClient("")
	client.Lang = lang
	uctx, ucancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer ucancel()
	done, err := client.SelfUpdate(uctx, protocol.Version, protocol.Commit, body.Force)
	if err != nil {
		writeError(w, http.StatusBadGateway, i18n.T(lang, "hub.update.failed", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "version": done.Latest, "previous": protocol.Version, "restarting": true,
	})
	// Let the response flush, then replace this process with the new binary.
	time.AfterFunc(700*time.Millisecond, func() {
		if err := update.ReExec(); err != nil {
			log.Printf("hub self-upgrade: re-exec failed, restart manually: %v", err)
		}
	})
}

func (s *Server) handleNodeUpdate(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Force bool `json:"force"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	nodeID := r.PathValue("id")
	rec, err := s.st.GetNode(nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, i18n.T(lang, "hub.err.unknown_node"))
		return
	}
	if !s.reg.Online(nodeID) {
		writeError(w, http.StatusBadGateway, i18n.T(lang, "hub.update.node_offline", rec.Name))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	st, err := s.updates.status(ctx, false, s.Lang())
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if update.IsDev(st.Latest) {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.update.no_release"))
		return
	}
	if !update.Newer(st.Latest, rec.Version) && !body.Force {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.update.node_up_to_date", rec.Name, update.DisplayVersion(rec.Version)))
		return
	}
	if !s.carriesBinary(rec.OS, rec.Arch) {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.update.no_binary", rec.OS, rec.Arch))
		return
	}
	var res protocol.UpgradeResult
	callCtx, ccancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer ccancel()
	if err := s.reg.Call(callCtx, nodeID, protocol.MethodUpgrade, "", protocol.UpgradeParams{Version: st.Latest}, &res); err != nil {
		writeError(w, http.StatusBadGateway, i18n.T(lang, "hub.update.node_failed", rec.Name, nodeError(lang, err)))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "node": rec.Name, "version": update.DisplayVersion(st.Latest)})
}

// pushNodeUpdate tells an auto-update node that a newer binary is available.
func (s *Server) pushNodeUpdate(nodeID string, hello protocol.NodeHello) {
	if update.Disabled() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	st, err := s.updates.status(ctx, false, s.Lang())
	if err != nil || update.IsDev(st.Latest) || !update.Newer(st.Latest, hello.Version) {
		return
	}
	if !s.updates.markPushed(nodeID) {
		return
	}
	raw, _ := json.Marshal(protocol.UpgradeParams{Version: st.Latest})
	if err := s.reg.Send(nodeID, &protocol.Envelope{Type: "update", Data: raw}); err != nil {
		log.Printf("push node update: %v", err)
	}
}

// updateLoop checks for new releases in the background so the UI and
// auto-update nodes see them without waiting for someone to open settings.
func (s *Server) updateLoop(ctx context.Context) {
	if update.Disabled() {
		return
	}
	// Give startup and the first node connections priority.
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
	}
	interval := 6 * time.Hour
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
			if _, err := s.updates.status(cctx, true, s.Lang()); err != nil {
				log.Printf("update check: %v", err)
			}
			cancel()
			timer.Reset(interval)
		}
	}
}

// carriesBinary reports whether this hub can serve a node build for the pair.
func (s *Server) carriesBinary(goos, goarch string) bool {
	if goos == "" || goarch == "" {
		return false
	}
	if goos == runtime.GOOS && goarch == runtime.GOARCH {
		return true
	}
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	return s.findDistBinary(goos, goarch, exe) != ""
}
