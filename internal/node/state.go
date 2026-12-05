package node

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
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
}

func openState(path string) (*stateStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	s := &stateStore{path: path, data: stateFile{Sessions: map[string]sessionState{}}}
	b, err := os.ReadFile(path)
	if err == nil {
		_ = json.Unmarshal(b, &s.data)
	}
	if s.data.Sessions == nil {
		s.data.Sessions = map[string]sessionState{}
	}
	return s, nil
}

func (s *stateStore) get(id string) (sessionState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.data.Sessions[id]
	return st, ok
}

func (s *stateStore) put(st sessionState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data.Sessions[st.ID] = st
	return s.saveLocked()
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

func (s *stateStore) saveLocked() error {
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
