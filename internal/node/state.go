package node

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	// stateWriteDelay coalesces bursts of hook updates into one disk write.
	// Hooks fire twice per tool call, so writing every put would rewrite the
	// whole state file dozens of times per session turn.
	stateWriteDelay = time.Second
	// stateRetention drops long-ended sessions from state.json.
	stateRetention = 7 * 24 * time.Hour
	// stateMaxSessions caps the file even when old sessions are not yet past
	// stateRetention. Running/waiting/idle sessions are never evicted.
	stateMaxSessions = 500
)

type sessionState struct {
	ID             string `json:"id"`
	Tmux           string `json:"tmux"`
	Cwd            string `json:"cwd"`
	Title          string `json:"title"`
	Model          string `json:"model,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	LastEventAt    int64  `json:"last_event_at"`
	LastStatus     string `json:"last_status"`
}

type stateFile struct {
	Sessions map[string]sessionState `json:"sessions"`
}

type stateStore struct {
	path string
	mu   sync.Mutex
	data stateFile

	dirty  bool
	gen    uint64
	closed bool
	timer  *time.Timer
	delay  time.Duration
	logf   func(string, ...any)
	saves  int // guarded by mu; used by tests
}

func openState(path string) (*stateStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	s := &stateStore{
		path: path, data: stateFile{Sessions: map[string]sessionState{}},
		delay: stateWriteDelay, logf: log.Printf,
	}
	b, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(b, &s.data)
	}
	if s.data.Sessions == nil {
		s.data.Sessions = map[string]sessionState{}
	}
	// Prune stale entries at startup so a long-lived node does not keep
	// carrying every session it has ever seen.
	if s.pruneLocked(time.Now()) > 0 {
		if err := s.saveLocked(); err != nil {
			s.logf("state: persist startup cleanup: %v", err)
		}
	}
	return s, nil
}

func (s *stateStore) get(id string) (sessionState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.data.Sessions[id]
	return st, ok
}

// put updates memory immediately and schedules a debounced disk write. It never
// blocks on I/O; callers that need the file on disk (tests, clean shutdown)
// call flush.
func (s *stateStore) put(st sessionState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Sessions[st.ID] = st
	s.dirty = true
	s.gen++
	s.scheduleLocked()
	return nil
}

func (s *stateStore) saveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saves
}

func (s *stateStore) all() []sessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]sessionState, 0, len(s.data.Sessions))
	for _, st := range s.data.Sessions {
		out = append(out, st)
	}
	return out
}

// flush writes pending changes synchronously. It stops the debounce timer so a
// later callback cannot race with the caller (for example a test reading the
// file right after flush).
func (s *stateStore) flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	if !s.dirty {
		return nil
	}
	if err := s.saveLocked(); err != nil {
		return err
	}
	s.dirty = false
	return nil
}

// close stops the timer and flushes remaining changes, for daemon shutdown.
func (s *stateStore) close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.flush()
}

func (s *stateStore) scheduleLocked() {
	if s.closed || s.timer != nil {
		return
	}
	s.timer = time.AfterFunc(s.delay, s.backgroundSave)
}

func (s *stateStore) backgroundSave() {
	s.mu.Lock()
	s.timer = nil
	if !s.dirty || s.closed {
		s.mu.Unlock()
		return
	}
	gen := s.gen
	err := s.saveLocked()
	s.mu.Unlock()
	if err != nil {
		s.logf("state: save %s: %v", s.path, err)
		// Keep the data dirty and retry on the next debounce tick; a full disk
		// or a transient rename failure must not silently lose status updates.
		s.mu.Lock()
		s.scheduleLocked()
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	// Puts that landed after saveLocked serialized the snapshot keep dirty set
	// and have already scheduled their own write.
	if s.gen == gen {
		s.dirty = false
	}
	s.mu.Unlock()
}

func (s *stateStore) saveLocked() error {
	s.pruneLocked(time.Now())
	s.saves++
	b, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// pruneLocked removes entries that are safe to forget: sessions ended long ago
// and, beyond the size cap, the oldest entries that are not live. Running,
// waiting and idle sessions are never pruned because the manager may still need
// their tmux name, cwd and status.
func (s *stateStore) pruneLocked(now time.Time) int {
	cutoff := now.Add(-stateRetention).UnixMilli()
	removed := 0
	for id, st := range s.data.Sessions {
		if st.LastEventAt < cutoff && prunableStatus(st.LastStatus) {
			delete(s.data.Sessions, id)
			removed++
		}
	}
	if len(s.data.Sessions) <= stateMaxSessions {
		return removed
	}
	type candidate struct {
		id string
		at int64
	}
	candidates := make([]candidate, 0, len(s.data.Sessions))
	for id, st := range s.data.Sessions {
		if prunableStatus(st.LastStatus) {
			candidates = append(candidates, candidate{id: id, at: st.LastEventAt})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].at == candidates[j].at {
			return candidates[i].id < candidates[j].id
		}
		return candidates[i].at < candidates[j].at
	})
	for _, c := range candidates {
		if len(s.data.Sessions) <= stateMaxSessions {
			break
		}
		delete(s.data.Sessions, c.id)
		removed++
	}
	return removed
}

func prunableStatus(status string) bool {
	switch status {
	case "running", "waiting", "idle":
		return false
	}
	return true
}
