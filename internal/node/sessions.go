package node

import (
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/creack/pty"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/tmux"
	"github.com/kanson1996/neutrino/internal/transcript"
)

// tuiReadyTimeout bounds how long a create/resume waits for Claude's TUI.
// Sending keys into an unrecognized screen (a trust dialog, the splash) can
// confirm a destructive default, so the default is to give the user time to
// answer the dialog in the terminal and only then fail with a clear error.
const tuiReadyTimeout = 30 * time.Second

type Manager struct {
	cfg         *config.NodeConfig
	tmux        *tmux.Client
	state       *stateStore
	data        string
	transcripts *transcript.Cache
	mu          sync.RWMutex
	overlay     map[string]string

	langMu sync.RWMutex
	lang   string

	// notify lets the manager surface prompt-readiness failures to the hub
	// without importing Node (which owns the outbound queue).
	notify func(*protocol.Notification)
	// Timeouts are fields so tests can shorten them.
	promptReadyTimeout time.Duration
	resumeReadyTimeout time.Duration

	resumeMu sync.Mutex
	resumes  map[string]*resumeLock
}

type resumeLock struct {
	mu   sync.Mutex
	refs int // guarded by Manager.resumeMu
}

type Terminal struct {
	ptmx *os.File
	cmd  *exec.Cmd
	once sync.Once
	done chan struct{}
	send func([]byte) error
}

func (t *Terminal) Write(p []byte) error {
	_, err := t.ptmx.Write(p)
	return err
}

func (t *Terminal) Resize(cols, rows int) {
	if cols > 0 && rows > 0 {
		_ = pty.Setsize(t.ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	}
}

func (t *Terminal) Close() {
	t.once.Do(func() {
		_ = t.ptmx.Close()
		if t.cmd.Process != nil {
			_ = t.cmd.Process.Kill()
		}
		_ = t.cmd.Wait()
		if t.done != nil {
			close(t.done)
		}
	})
}

func (t *Terminal) Done() <-chan struct{} { return t.done }

func NewManager(cfg *config.NodeConfig) (*Manager, error) {
	data := cfg.DataDir
	if data == "" {
		data = config.DataDir()
	}
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, err
	}
	st, err := openState(data + "/state.json")
	if err != nil {
		return nil, err
	}
	return &Manager{
		cfg: cfg, tmux: tmux.New(cfg.TmuxBin), state: st, data: data,
		transcripts:        transcript.NewCache(8),
		overlay:            map[string]string{},
		lang:               i18n.EN,
		promptReadyTimeout: tuiReadyTimeout,
		resumeReadyTimeout: tuiReadyTimeout,
		resumes:            map[string]*resumeLock{},
	}, nil
}

// SetLang switches the language used for notifications, errors and default
// session titles. It is called when the hub broadcasts a language change.
func (m *Manager) SetLang(lang string) {
	l := i18n.Normalize(lang)
	if l == "" {
		l = i18n.EN
	}
	m.langMu.Lock()
	m.lang = l
	m.langMu.Unlock()
	if m.transcripts != nil {
		m.transcripts.SetLang(l)
	}
}

// Lang returns the node's current language ("en" by default).
func (m *Manager) Lang() string {
	m.langMu.RLock()
	defer m.langMu.RUnlock()
	if m.lang == "" {
		return i18n.EN
	}
	return m.lang
}

// SetNotifier wires notifications (e.g. "terminal not ready") into the node's
// outbound queue.
func (m *Manager) SetNotifier(fn func(*protocol.Notification)) {
	m.notify = fn
}

func (m *Manager) notifyPromptNotReady(id string, st sessionState, err error) {
	if m.notify == nil {
		return
	}
	lang := m.Lang()
	title := st.Title
	if title == "" {
		title = id
	}
	body := i18n.T(lang, "node.session.prompt_not_sent", title, err)
	m.notify(&protocol.Notification{
		ID:        fmt.Sprintf("%d-%s", protocol.NowMillis(), newUUID()[:8]),
		NodeID:    m.cfg.NodeID,
		NodeName:  m.cfg.Name,
		SessionID: id,
		Kind:      "warning",
		Title:     i18n.T(lang, "node.session.terminal_not_ready_title"),
		Body:      body,
		CreatedAt: protocol.NowMillis(),
	})
}

// Close flushes pending state writes so a clean shutdown does not lose the
// last status updates. It is safe to call once; put/flush remain usable in
// tests that only exercise the store directly.
func (m *Manager) Close() error {
	return m.state.close()
}

func (m *Manager) List() ([]protocol.SessionInfo, error) {
	metas, err := transcript.ScanSessionsLang(m.cfg.ClaudeDir, m.Lang())
	if err != nil {
		return nil, err
	}
	states := m.state.all()
	stateByID := map[string]sessionState{}
	for _, st := range states {
		stateByID[st.ID] = st
	}
	seen := map[string]bool{}
	out := make([]protocol.SessionInfo, 0, len(metas)+len(states))
	for _, meta := range metas {
		seen[meta.ID] = true
		info := protocol.SessionInfo{
			ID: meta.ID, Cwd: meta.Cwd, Title: meta.Title,
			Source: protocol.SourceNative, Status: protocol.StatusEnded,
			LastActive: meta.LastActive, Resumable: true,
		}
		if st, ok := stateByID[meta.ID]; ok {
			info.Source = protocol.SourceNeutrino
			info.CreatedAt = st.CreatedAt
			info.Model = st.Model
			info.PermissionMode = st.PermissionMode
			if st.Title != "" {
				info.Title = st.Title
			}
			if st.Cwd != "" {
				info.Cwd = st.Cwd
			}
			if st.LastEventAt > info.LastActive {
				info.LastActive = st.LastEventAt
			}
			info.Live = m.tmux.HasSession(st.Tmux)
			info.Attachable = info.Live
			info.Status = m.liveStatus(st)
		} else if s := m.getOverlay(meta.ID); s != "" {
			info.Status = s
		}
		out = append(out, info)
	}
	for _, st := range states {
		if seen[st.ID] {
			continue
		}
		out = append(out, m.infoFromState(st))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActive > out[j].LastActive })
	return out, nil
}

func (m *Manager) LiveCount() int {
	n := 0
	for _, st := range m.state.all() {
		if m.tmux.HasSession(st.Tmux) {
			n++
		}
	}
	return n
}

func (m *Manager) infoFromState(st sessionState) protocol.SessionInfo {
	live := m.tmux.HasSession(st.Tmux)
	last := st.LastEventAt
	if st.CreatedAt > last {
		last = st.CreatedAt
	}
	return protocol.SessionInfo{
		ID: st.ID, Cwd: st.Cwd, Title: st.Title, Source: protocol.SourceNeutrino,
		Status: m.liveStatus(st), Model: st.Model, PermissionMode: st.PermissionMode,
		LastActive: last, CreatedAt: st.CreatedAt, Attachable: live, Live: live,
	}
}

func (m *Manager) liveStatus(st sessionState) string {
	if !m.tmux.HasSession(st.Tmux) {
		return protocol.StatusEnded
	}
	if dead, code, err := m.tmux.PaneInfo(st.Tmux); err == nil && dead {
		if code != 0 {
			return protocol.StatusFailed
		}
		return protocol.StatusEnded
	}
	switch st.LastStatus {
	case protocol.StatusWaiting, protocol.StatusIdle, protocol.StatusRunning:
		return st.LastStatus
	default:
		return protocol.StatusRunning
	}
}

func (m *Manager) Create(p protocol.CreateSessionParams) (protocol.SessionInfo, error) {
	cwd, err := config.EnsureWithinRoots(p.Cwd, m.cfg.AllowedRoots)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	title := strings.TrimSpace(p.Title)
	if title == "" {
		title = firstLine(p.Prompt)
	}
	if title == "" {
		title = i18n.T(m.Lang(), "node.session.new_title")
	}
	id := authUUID()
	args := []string{"--session-id", id, "-n", title}
	if p.Model != "" {
		args = append(args, "--model", p.Model)
	}
	if p.PermissionMode != "" {
		if !validPermissionMode(p.PermissionMode) {
			return protocol.SessionInfo{}, fmt.Errorf("unsupported permission mode %q", p.PermissionMode)
		}
		args = append(args, "--permission-mode", p.PermissionMode)
	}
	command := commandLine(m.cfg.ClaudeBin, args...)
	name, err := m.createTmux(id, cwd, command)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	if err := m.waitSession(name, 3*time.Second); err != nil {
		return protocol.SessionInfo{}, err
	}
	now := protocol.NowMillis()
	st := sessionState{
		ID: id, Tmux: name, Cwd: cwd, Title: title, Model: p.Model,
		PermissionMode: p.PermissionMode, CreatedAt: now, LastEventAt: now,
		LastStatus: protocol.StatusRunning,
	}
	if err := m.state.put(st); err != nil {
		return protocol.SessionInfo{}, err
	}
	if strings.TrimSpace(p.Prompt) != "" {
		go func() {
			if err := m.waitPromptReady(id, m.promptReadyTimeout); err != nil {
				log.Printf("session %s: initial prompt not sent: %v", id, err)
				m.notifyPromptNotReady(id, st, err)
				return
			}
			_ = m.Input(id, protocol.InputParams{Text: p.Prompt})
		}()
	}
	return m.infoFromState(st), nil
}

func (m *Manager) terminalNotReadyError() error {
	return errors.New(i18n.T(m.Lang(), "node.session.terminal_not_ready"))
}

// waitPromptReady waits until Claude's TUI can accept the initial prompt.
// Startup dialogs (notably the folder-trust prompt) must never receive it:
// typing there plus Enter confirms the highlighted default ("No, exit"), which
// kills the session before it starts. While a dialog is showing, the session is
// marked waiting so the UI asks the user to handle it in the terminal. An
// unrecognized screen is also not ready: only an explicit ready marker lets the
// prompt through.
func (m *Manager) waitPromptReady(id string, timeout time.Duration) error {
	st, ok := m.state.get(id)
	if !ok {
		return fmt.Errorf("session %s is not managed by neutrino", id)
	}
	deadline := time.Now().Add(timeout)
	waiting := false
	for time.Now().Before(deadline) {
		if !m.tmux.HasSession(st.Tmux) {
			return errors.New(i18n.T(m.Lang(), "node.session.exited_immediately"))
		}
		text, err := m.tmux.Capture(st.Tmux, false, 60)
		if err == nil {
			switch {
			case startupDialogVisible(text):
				if !waiting {
					m.setStatus(id, protocol.StatusWaiting)
					waiting = true
				}
			case claudeReady(text):
				if waiting {
					m.setStatus(id, protocol.StatusRunning)
				}
				return nil
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
	return m.terminalNotReadyError()
}

// startupDialogMarkers is the table used to recognize a blocking startup dialog.
// It is intentionally multilingual: a localized TUI must not be mistaken for a
// ready prompt, because the initial message would answer the dialog.
var startupDialogMarkers = []string{
	"trust this folder",
	"trust the files in this folder",
	"enter to confirm",
	"esc to cancel",
	"信任此文件夹",
	"信任此文件夾",
	"信任此資料夾",
	"信任此目录",
	"信任当前文件夹",
	"回车确认",
	"按回车确认",
	"确认并继续",
	"esc 取消",
	"按 esc 取消",
	"このフォルダを信頼",
	"enter で確認",
	"esc でキャンセル",
	"confiar en esta carpeta",
	"enter para confirmar",
	"esc para cancelar",
}

func startupDialogVisible(pane string) bool {
	low := strings.ToLower(pane)
	for _, marker := range startupDialogMarkers {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func claudeInputReady(pane string) bool {
	return strings.Contains(pane, `Try "`)
}

// claudeReady reports whether the TUI is at an interactive screen. A new
// session shows the "Try ..." placeholder; a resumed one shows the restored
// conversation with the shortcut footer instead.
func claudeReady(pane string) bool {
	return claudeInputReady(pane) ||
		strings.Contains(pane, "shift+tab to cycle") ||
		strings.Contains(pane, "? for shortcuts")
}

func (m *Manager) Resume(id string) (protocol.SessionInfo, error) {
	if !transcript.ValidID(id) {
		return protocol.SessionInfo{}, fmt.Errorf("invalid session id %q", id)
	}
	// Serialize resumes of the same session: two concurrent requests would both
	// rename/back up the transcript and race to create the same tmux session.
	// The second one waits and then returns the already-live session.
	unlock := m.lockResume(id)
	defer unlock()
	if st, ok := m.state.get(id); ok && m.tmux.HasSession(st.Tmux) {
		return m.infoFromState(st), nil
	}
	// Claude cannot resume a conversation that was never written to disk. Do
	// this check before creating a tmux session so the UI gets a clear error
	// instead of a session that dies a second later.
	path, err := transcript.FindByID(m.cfg.ClaudeDir, id)
	if err != nil {
		return protocol.SessionInfo{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.session.no_transcript", id))
	}
	// Claude cannot --resume an <id>.orphaned-*.jsonl file, but that is just
	// the transcript of an ended session under another name. Put it back under
	// the canonical name so a resume really continues the conversation. A small
	// metadata-only <id>.jsonl (last-prompt/custom-title) may sit in its place
	// after Claude shut down; keep it as a backup and restore the real file.
	canonical := filepath.Join(filepath.Dir(path), id+".jsonl")
	if path != canonical {
		if _, statErr := os.Stat(canonical); statErr == nil {
			if transcript.HasConversation(canonical) {
				path = canonical
			} else {
				backup := filepath.Join(filepath.Dir(canonical),
					id+".meta-"+strconv.FormatInt(time.Now().UnixMilli(), 10)+".bak")
				if err := os.Rename(canonical, backup); err != nil {
					return protocol.SessionInfo{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.session.restore_failed", filepath.Base(path), err))
				}
				if err := os.Rename(path, canonical); err != nil {
					_ = os.Rename(backup, canonical)
					return protocol.SessionInfo{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.session.restore_failed", filepath.Base(path), err))
				}
				path = canonical
			}
		} else if err := os.Rename(path, canonical); err != nil {
			return protocol.SessionInfo{}, fmt.Errorf("%s", i18n.T(m.Lang(), "node.session.restore_failed", filepath.Base(path), err))
		} else {
			path = canonical
		}
	}
	var cwd, title string
	if st, ok := m.state.get(id); ok {
		cwd, title = st.Cwd, st.Title
	}
	if cwd == "" {
		sess, err := transcript.ParseFileLang(path, m.Lang())
		if err != nil {
			return protocol.SessionInfo{}, err
		}
		cwd, title = sess.Meta.Cwd, sess.Meta.Title
	}
	if title == "" {
		title = i18n.T(m.Lang(), "node.session.resumed_title")
	}
	if _, err := config.EnsureWithinRoots(cwd, m.cfg.AllowedRoots); err != nil {
		return protocol.SessionInfo{}, err
	}
	args := []string{"--resume", id, "-n", title}
	command := commandLine(m.cfg.ClaudeBin, args...)
	name, err := m.createTmux(id, cwd, command)
	if err != nil {
		return protocol.SessionInfo{}, err
	}
	now := protocol.NowMillis()
	st := sessionState{ID: id, Tmux: name, Cwd: cwd, Title: title, CreatedAt: now, LastEventAt: now, LastStatus: protocol.StatusRunning}
	if err := m.state.put(st); err != nil {
		return protocol.SessionInfo{}, err
	}
	// tmux reports the session as created even when Claude immediately exits,
	// so wait for the TUI before telling the user the resume worked.
	if err := m.waitResumeStarted(id, name, m.resumeReadyTimeout); err != nil {
		if m.tmux.HasSession(name) {
			_ = m.tmux.KillSession(name)
		}
		return protocol.SessionInfo{}, err
	}
	if cur, ok := m.state.get(id); ok {
		st = cur
	}
	info := m.infoFromState(st)
	info.Resumable = true
	return info, nil
}

// waitResumeStarted distinguishes a working resumed session from one whose
// Claude process exited during startup. While a startup dialog is visible the
// session is marked waiting so the UI disables the composer and asks the user
// to answer it in the terminal. It never guesses: an unrecognized screen keeps
// waiting until the explicit ready marker appears or the timeout expires.
func (m *Manager) waitResumeStarted(id, name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !m.tmux.HasSession(name) {
			return errors.New(i18n.T(m.Lang(), "node.session.exited_immediately_resume"))
		}
		text, err := m.tmux.Capture(name, false, 80)
		if err == nil {
			switch {
			case startupDialogVisible(text):
				m.setStatus(id, protocol.StatusWaiting)
				go m.watchStartupDialog(id, name)
				return nil
			case claudeReady(text):
				return nil
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return m.terminalNotReadyError()
}

// watchStartupDialog flips the session back to running once the user has
// answered a startup dialog (typically folder trust) in the terminal.
func (m *Manager) watchStartupDialog(id, name string) {
	deadline := time.Now().Add(10 * time.Minute)
	clear := 0
	for time.Now().Before(deadline) {
		if !m.tmux.HasSession(name) {
			return
		}
		text, err := m.tmux.Capture(name, false, 80)
		if err == nil {
			if claudeReady(text) {
				m.setStatus(id, protocol.StatusRunning)
				return
			}
			if startupDialogVisible(text) {
				clear = 0
			} else if clear++; clear >= 5 {
				m.setStatus(id, protocol.StatusRunning)
				return
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (m *Manager) Messages(id string, limit int) ([]protocol.Message, error) {
	path, err := transcript.FindByID(m.cfg.ClaudeDir, id)
	if err != nil {
		return []protocol.Message{}, nil
	}
	msgs, err := m.transcripts.Messages(path, limit)
	if err != nil {
		return nil, err
	}
	if msgs == nil {
		msgs = []protocol.Message{}
	}
	return msgs, nil
}

func (m *Manager) Input(id string, p protocol.InputParams) error {
	st, ok := m.state.get(id)
	if !ok {
		return fmt.Errorf("session %s is not managed by neutrino (read-only)", id)
	}
	if !m.tmux.HasSession(st.Tmux) {
		return fmt.Errorf("session %s is not running; resume it first", id)
	}
	if err := m.tmux.SendText(st.Tmux, p.Text); err != nil {
		return err
	}
	m.setStatus(id, protocol.StatusRunning)
	return nil
}

func (m *Manager) Key(id string, p protocol.KeyParams) error {
	st, ok := m.state.get(id)
	if !ok {
		return fmt.Errorf("session %s is not managed by neutrino", id)
	}
	if !m.tmux.HasSession(st.Tmux) {
		return fmt.Errorf("session %s is not running", id)
	}
	if err := m.tmux.SendKey(st.Tmux, p.Key); err != nil {
		return err
	}
	if p.Key == "Enter" || p.Key == "y" || p.Key == "n" || len(p.Key) == 1 {
		m.setStatus(id, protocol.StatusRunning)
	}
	return nil
}

func (m *Manager) Stop(id string) error {
	st, ok := m.state.get(id)
	if !ok {
		return fmt.Errorf("session %s is not managed by neutrino", id)
	}
	if m.tmux.HasSession(st.Tmux) {
		if err := m.tmux.KillSession(st.Tmux); err != nil {
			return err
		}
	}
	st.LastStatus = protocol.StatusEnded
	st.LastEventAt = protocol.NowMillis()
	return m.state.put(st)
}

func (m *Manager) Pane(id string) (protocol.PaneResult, error) {
	st, ok := m.state.get(id)
	if !ok || !m.tmux.HasSession(st.Tmux) {
		return protocol.PaneResult{}, fmt.Errorf("session %s is not running", id)
	}
	text, err := m.tmux.Capture(st.Tmux, false, 120)
	if err != nil {
		return protocol.PaneResult{}, err
	}
	return protocol.PaneResult{Text: text, Options: parseOptions(text)}, nil
}

func (m *Manager) Attach(id string, cols, rows int, send func([]byte) error) (*Terminal, error) {
	st, ok := m.state.get(id)
	if !ok {
		return nil, fmt.Errorf("session %s is not managed by neutrino", id)
	}
	if !m.tmux.HasSession(st.Tmux) {
		return nil, fmt.Errorf("session %s is not running", id)
	}
	cmd := exec.Command(m.cfg.TmuxBin, "attach-session", "-t", st.Tmux)
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	if cols <= 0 || rows <= 0 {
		cols, rows = 100, 30
	}
	_ = pty.Setsize(ptmx, &pty.Winsize{Cols: uint16(cols), Rows: uint16(rows)})
	term := &Terminal{ptmx: ptmx, cmd: cmd, done: make(chan struct{}), send: send}
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := ptmx.Read(buf)
			if n > 0 {
				if sendErr := send(buf[:n]); sendErr != nil {
					break
				}
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					// The client will display the closed terminal; no need to spam logs.
				}
				break
			}
		}
		term.Close()
	}()
	return term, nil
}

func (m *Manager) SetOverlayStatus(id, status string) {
	m.mu.Lock()
	if status == "" {
		delete(m.overlay, id)
	} else {
		m.overlay[id] = status
	}
	m.mu.Unlock()
}

func (m *Manager) getOverlay(id string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.overlay[id]
}

func (m *Manager) setStatus(id, status string) {
	if status == "" {
		return
	}
	if st, ok := m.state.get(id); ok {
		st.LastStatus = status
		st.LastEventAt = protocol.NowMillis()
		_ = m.state.put(st)
		return
	}
	m.SetOverlayStatus(id, status)
}

func (m *Manager) SessionInfo(id string) (protocol.SessionInfo, bool) {
	if st, ok := m.state.get(id); ok {
		return m.infoFromState(st), true
	}
	for _, meta := range m.mustScan() {
		if meta.ID == id {
			status := m.getOverlay(id)
			if status == "" {
				status = protocol.StatusEnded
			}
			return protocol.SessionInfo{ID: id, Cwd: meta.Cwd, Title: meta.Title, Source: protocol.SourceNative, Status: status, LastActive: meta.LastActive}, true
		}
	}
	return protocol.SessionInfo{}, false
}

func (m *Manager) PaneOptions(id string) []protocol.ApprovalOption {
	st, ok := m.state.get(id)
	if !ok || !m.tmux.HasSession(st.Tmux) {
		return nil
	}
	text, err := m.tmux.Capture(st.Tmux, false, 120)
	if err != nil {
		return nil
	}
	return parseOptions(text)
}

func (m *Manager) LastAssistantText(id string) string {
	path, err := transcript.FindByID(m.cfg.ClaudeDir, id)
	if err != nil {
		return ""
	}
	text, err := m.transcripts.LastAssistantText(path)
	if err != nil {
		return ""
	}
	return truncate(text, 240)
}

func (m *Manager) mustScan() []transcript.SessionMeta {
	metas, _ := transcript.ScanSessionsLang(m.cfg.ClaudeDir, m.Lang())
	return metas
}

func (m *Manager) waitSession(name string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if m.tmux.HasSession(name) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("tmux session %s did not start", name)
}

// lockResume returns an unlock function for the per-session resume mutex.
// Entries are reference-counted and dropped once the last waiter is done, so
// the map only holds ids with resumes in flight.
func (m *Manager) lockResume(id string) func() {
	m.resumeMu.Lock()
	l := m.resumes[id]
	if l == nil {
		l = &resumeLock{}
		m.resumes[id] = l
	}
	l.refs++
	m.resumeMu.Unlock()
	l.mu.Lock()
	return func() {
		l.mu.Unlock()
		m.resumeMu.Lock()
		l.refs--
		if l.refs == 0 {
			delete(m.resumes, id)
		}
		m.resumeMu.Unlock()
	}
}

// tmuxCandidates lists names to try, shortest (and historical) first. A state
// entry's Tmux field always wins so existing sessions keep working, then the
// 8-char prefix is kept for compatibility, followed by longer prefixes up to the
// full id to resolve collisions.
func (m *Manager) tmuxCandidates(id string) []string {
	seen := map[string]bool{}
	var out []string
	add := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	if st, ok := m.state.get(id); ok {
		add(st.Tmux)
	}
	for _, n := range []int{8, 12, 16} {
		if len(id) > n {
			add("neu-" + id[:n])
		}
	}
	add("neu-" + id)
	return out
}

func duplicateTmuxSession(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "duplicate session") || strings.Contains(s, "already exists")
}

// createTmux creates a detached tmux session, retrying with a longer id prefix
// when the short name is already used by an unrelated session.
func (m *Manager) createTmux(id, cwd, command string) (string, error) {
	candidates := m.tmuxCandidates(id)
	inUse := map[string]bool{}
	names, listErr := m.tmux.ListSessions()
	if listErr == nil {
		for _, name := range names {
			inUse[name] = true
		}
	}
	for _, name := range candidates {
		// When list-sessions is unavailable, fall back to probing each name.
		if inUse[name] || (listErr != nil && m.tmux.HasSession(name)) {
			continue
		}
		if err := m.tmux.NewSession(name, cwd, command); err != nil {
			if duplicateTmuxSession(err) {
				continue
			}
			return "", err
		}
		return name, nil
	}
	return "", fmt.Errorf("%s", i18n.T(m.Lang(), "node.session.tmux_conflict", id))
}

func tmuxName(id string) string {
	if len(id) > 8 {
		id = id[:8]
	}
	return "neu-" + id
}

func commandLine(bin string, args ...string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, tmux.Quote(bin))
	for _, a := range args {
		parts = append(parts, tmux.Quote(a))
	}
	return strings.Join(parts, " ")
}

func validPermissionMode(mode string) bool {
	switch mode {
	case "acceptEdits", "auto", "bypassPermissions", "manual", "dontAsk", "plan":
		return true
	}
	return false
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return truncate(strings.Join(strings.Fields(s), " "), 48)
}

var optionRe = regexp.MustCompile(`^\s*[❯>]?\s*(\d{1,2})\.\s+(.+?)\s*$`)

func parseOptions(text string) []protocol.ApprovalOption {
	lines := strings.Split(text, "\n")
	byKey := map[string]string{}
	var order []string
	for _, line := range lines {
		m := optionRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
		if m == nil {
			continue
		}
		key, label := m[1], strings.TrimSpace(m[2])
		if label == "" {
			continue
		}
		if _, ok := byKey[key]; !ok {
			order = append(order, key)
		}
		byKey[key] = truncate(label, 80)
	}
	if len(order) > 6 {
		order = order[len(order)-6:]
	}
	out := make([]protocol.ApprovalOption, 0, len(order))
	for _, k := range order {
		out = append(out, protocol.ApprovalOption{Key: k, Label: byKey[k]})
	}
	return out
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// authUUID is kept here to avoid importing auth (which pulls in argon2) into
// every session file; it produces the same RFC 4122 v4 format.
func authUUID() string {
	return newUUID()
}
