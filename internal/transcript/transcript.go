package transcript

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

type SessionMeta struct {
	ID            string
	Cwd           string
	Title         string
	Path          string
	LastActive    int64
	MessageCount  int
	FirstUser     string
	LastAssistant string
}

type Session struct {
	Meta     SessionMeta
	Messages []protocol.Message
}

type record struct {
	Type        string         `json:"type"`
	SessionID   string         `json:"sessionId"`
	Cwd         string         `json:"cwd"`
	Timestamp   string         `json:"timestamp"`
	IsSidechain bool           `json:"isSidechain"`
	UUID        string         `json:"uuid"`
	Message     *recordMessage `json:"message"`
	AITitle     string         `json:"aiTitle"`
	Summary     string         `json:"summary"`
	LastPrompt  string         `json:"lastPrompt"`
	APIBlockIdx *int           `json:"apiBlockIndex"`
	Operation   string         `json:"operation"`
}

type recordMessage struct {
	ID      string          `json:"id"`
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type rawBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	IsError   bool            `json:"is_error"`
}

func ProjectsDir(root string) string { return filepath.Join(root, "projects") }

func FindByID(root, id string) (string, error) {
	if !safeID(id) {
		return "", fmt.Errorf("invalid session id")
	}
	// Claude Code normally stores <id>.jsonl, but it also leaves
	// <id>.orphaned-<timestamp>-<hash>.jsonl files. Worse, when a session
	// shuts down it can write a tiny metadata-only <id>.jsonl (last-prompt,
	// custom-title, agent-name) next to an orphaned file that holds the real
	// conversation. Every candidate must be inspected, not just the first name
	// that matches.
	seen := map[string]bool{}
	var paths []string
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}
	for _, pattern := range []string{id + ".jsonl", id + ".*.jsonl"} {
		matches, _ := filepath.Glob(filepath.Join(ProjectsDir(root), "*", pattern))
		for _, m := range matches {
			add(m)
		}
	}
	if len(paths) == 0 {
		err := filepath.WalkDir(ProjectsDir(root), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if name == id+".jsonl" || (strings.HasPrefix(name, id+".") && strings.HasSuffix(name, ".jsonl")) {
				add(path)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
	}
	if len(paths) == 0 {
		return "", fmt.Errorf("transcript for session %s not found", id)
	}
	return pickTranscript(paths, id), nil
}

// HasConversation reports whether a transcript holds at least one message
// record. Claude also writes small metadata-only files (last-prompt,
// custom-title, agent-name) under the canonical <id>.jsonl name; those share
// the session id but have no conversation and must not shadow the real file.
func HasConversation(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var r record
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		if r.Message != nil && (r.Message.Role == "user" || r.Message.Role == "assistant") {
			return true
		}
	}
	return false
}

// pickTranscript chooses the file that actually holds the conversation.
// Content-bearing files win over metadata-only stubs; among those the newest
// one wins (Claude appends to the canonical file when it resumes).
func pickTranscript(paths []string, id string) string {
	isCanonical := func(p string) bool { return filepath.Base(p) == id+".jsonl" }
	var withContent []string
	for _, p := range paths {
		if HasConversation(p) {
			withContent = append(withContent, p)
		}
	}
	if len(withContent) == 0 {
		for _, p := range paths {
			if isCanonical(p) {
				return p
			}
		}
		return paths[0]
	}
	best := withContent[0]
	bestTime := statMillis(best)
	for _, p := range withContent[1:] {
		t := statMillis(p)
		if t > bestTime || (t == bestTime && isCanonical(p) && !isCanonical(best)) {
			best, bestTime = p, t
		}
	}
	return best
}

func statMillis(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return st.ModTime().UnixMilli()
}

func ScanSessions(root string) ([]SessionMeta, error) {
	return ScanSessionsLang(root, i18n.EN)
}

// ScanSessionsLang is ScanSessions with an explicit language for fallback titles.
func ScanSessionsLang(root, lang string) ([]SessionMeta, error) {
	var out []SessionMeta
	index := map[string]int{}
	err := filepath.WalkDir(ProjectsDir(root), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		meta, err := ParseMetaFileLang(path, lang)
		if err != nil || meta.ID == "" {
			return nil
		}
		if i, ok := index[meta.ID]; ok {
			out[i] = preferMeta(out[i], meta)
			return nil
		}
		index[meta.ID] = len(out)
		out = append(out, meta)
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActive > out[j].LastActive })
	return out, nil
}

// preferMeta keeps the listing free of duplicate cards when Claude left both a
// canonical metadata stub and an orphaned transcript for the same session id.
func preferMeta(a, b SessionMeta) SessionMeta {
	aHas, bHas := HasConversation(a.Path), HasConversation(b.Path)
	if aHas != bHas {
		if aHas {
			return a
		}
		return b
	}
	if b.LastActive > a.LastActive {
		return b
	}
	return a
}

// ParseMetaFile reads only the head and tail of a transcript. Session lists
// must stay fast even when Claude Code has written hundreds of megabytes of
// tool output into a project's transcript.
func ParseMetaFile(path string) (SessionMeta, error) {
	return ParseMetaFileLang(path, i18n.EN)
}

// ParseMetaFileLang is ParseMetaFile with an explicit language for fallback titles.
func ParseMetaFileLang(path, lang string) (SessionMeta, error) {
	f, err := os.Open(path)
	if err != nil {
		return SessionMeta{}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return SessionMeta{}, err
	}
	meta := SessionMeta{
		ID:   strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		Path: path, LastActive: st.ModTime().UnixMilli(),
	}
	titleSet := false
	const window = 512 * 1024
	// Head: session id, cwd, first user prompt, and early titles.
	if _, err := f.Seek(0, io.SeekStart); err == nil {
		scanMeta(f, window, false, &meta, &titleSet)
	}
	// Tail: ai-title, last prompt, cwd, and recent timestamps.
	if st.Size() > 0 {
		start := st.Size() - window
		if start < 0 {
			start = 0
		}
		if _, err := f.Seek(start, io.SeekStart); err == nil {
			scanMeta(f, window, start > 0, &meta, &titleSet)
		}
	}
	if meta.Title == "" {
		meta.Title = i18n.T(lang, "transcript.fallback_title", shortID(meta.ID))
	}
	return meta, nil
}

func scanMeta(f *os.File, limit int64, tail bool, meta *SessionMeta, titleSet *bool) {
	sc := bufio.NewScanner(io.LimitReader(f, limit))
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if tail && first {
			// A tail window can start in the middle of a JSONL record.
			first = false
			if !strings.HasPrefix(line, "{") {
				continue
			}
		}
		first = false
		var r record
		if json.Unmarshal([]byte(line), &r) != nil {
			continue
		}
		if r.SessionID != "" {
			meta.ID = r.SessionID
		}
		if r.Cwd != "" && meta.Cwd == "" {
			meta.Cwd = r.Cwd
		}
		if r.AITitle != "" {
			meta.Title = strings.TrimSpace(r.AITitle)
			*titleSet = true
		} else if r.Summary != "" && *titleSet == false {
			meta.Title = strings.TrimSpace(r.Summary)
		} else if r.LastPrompt != "" && meta.Title == "" {
			meta.Title = cleanTitle(r.LastPrompt)
		}
		if r.Message == nil || r.Message.Role != "user" || r.IsSidechain {
			continue
		}
		text := recordText(r.Message.Content)
		if text == "" || meta.FirstUser != "" {
			continue
		}
		meta.FirstUser = text
		if !*titleSet && meta.Title == "" {
			meta.Title = cleanTitle(text)
		}
	}
}

func recordText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return strings.TrimSpace(str)
	}
	var blocks []rawBlock
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func ParseFile(path string) (*Session, error) {
	return ParseFileLang(path, i18n.EN)
}

// ParseFileLang is ParseFile with an explicit language for fallback titles.
func ParseFileLang(path, lang string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		st = nil
	}
	s, _, _, err := parseAll(f, st, path, lang)
	return s, err
}

// parseState carries the cross-line state needed to merge assistant chunks.
// parseAll returns it so an incremental parse can continue where the last one
// stopped without replaying earlier records.
type parseState struct {
	fallbackTime  time.Time
	seenAssistant map[string]int
	blockKeys     map[string]int
	titleSet      bool
	titleFallback bool
}

func newParseState(fallback time.Time) *parseState {
	return &parseState{
		fallbackTime:  fallback,
		seenAssistant: map[string]int{},
		blockKeys:     map[string]int{},
	}
}

func parseAll(f *os.File, st os.FileInfo, path, lang string) (*Session, *parseState, int64, error) {
	fallbackTime := time.Now()
	if st != nil {
		fallbackTime = st.ModTime()
	}
	s := &Session{Meta: SessionMeta{
		Path:       path,
		ID:         strings.TrimSuffix(filepath.Base(path), ".jsonl"),
		LastActive: fallbackTime.UnixMilli(),
	}}
	state := newParseState(fallbackTime)
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, nil, 0, err
	}
	consumed, err := scanCompleteLines(f, func(line []byte) {
		s.applyLine(line, state)
	})
	if err != nil {
		// Never hand back a partially parsed session: a too-long record must
		// surface as an error so the node API can report it instead of silently
		// showing a truncated or frozen conversation.
		return nil, nil, consumed, err
	}
	s.finalize(state, lang)
	return s, state, consumed, nil
}

// applyLine folds one complete JSONL record into the session.
func (s *Session) applyLine(line []byte, state *parseState) {
	if len(strings.TrimSpace(string(line))) == 0 {
		return
	}
	var r record
	if err := json.Unmarshal(line, &r); err != nil {
		return
	}
	if r.SessionID != "" {
		s.Meta.ID = r.SessionID
	}
	if r.Cwd != "" && s.Meta.Cwd == "" {
		s.Meta.Cwd = r.Cwd
	}
	ts := parseTime(r.Timestamp, state.fallbackTime)
	if ts > s.Meta.LastActive {
		s.Meta.LastActive = ts
	}
	if r.AITitle != "" {
		s.Meta.Title = strings.TrimSpace(r.AITitle)
		state.titleSet = true
		state.titleFallback = false
	}
	if r.Summary != "" && !state.titleSet {
		s.Meta.Title = strings.TrimSpace(r.Summary)
		state.titleFallback = false
	}
	if r.LastPrompt != "" && (s.Meta.Title == "" || state.titleFallback) {
		s.Meta.Title = cleanTitle(r.LastPrompt)
		state.titleFallback = false
	}
	if r.Message == nil || r.Type == "summary" || r.Type == "ai-title" {
		return
	}
	msg, blocks, text := convert(r)
	if len(blocks) == 0 {
		return
	}
	if msg.Role == "user" && s.Meta.FirstUser == "" && text != "" && !r.IsSidechain {
		s.Meta.FirstUser = text
		if !state.titleSet && (s.Meta.Title == "" || state.titleFallback) {
			s.Meta.Title = cleanTitle(text)
			state.titleFallback = false
		}
	}
	if msg.Role == "assistant" {
		for _, b := range blocks {
			if b.Type == "text" && b.Text != "" {
				s.Meta.LastAssistant = b.Text
			}
		}
		mergeAssistant(s, msg, blocks, &r, state.seenAssistant, state.blockKeys)
		return
	}
	s.Messages = append(s.Messages, msg)
}

func (s *Session) finalize(state *parseState, lang string) {
	if s.Meta.Title == "" {
		s.Meta.Title = i18n.T(lang, "transcript.fallback_title", shortID(s.Meta.ID))
		state.titleFallback = true
	}
	s.Meta.MessageCount = len(s.Messages)
}

// scanMaxBytes bounds one JSONL record. Claude appends large tool results as a
// single line, so the limit is generous; a record beyond it is reported as an
// error instead of silently ending the scan. Tests lower it to exercise the
// error path with small fixtures.
var scanMaxBytes = 64 << 20

// scanCompleteLines parses only newline-terminated records. A trailing partial
// JSONL write is left for the next call instead of being half-parsed. The
// returned count is the number of bytes consumed, including newlines; on a
// scanner error (notably bufio.ErrTooLong) callers must not advance any
// persisted offset, because the scan stopped before the end of the input.
func scanCompleteLines(r io.Reader, fn func([]byte)) (int64, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), scanMaxBytes)
	sc.Split(splitCompleteLines)
	var consumed int64
	for sc.Scan() {
		line := sc.Bytes()
		consumed += int64(len(line)) + 1
		fn(line)
	}
	if err := sc.Err(); err != nil {
		return consumed, fmt.Errorf("scan transcript: %w", err)
	}
	return consumed, nil
}

func splitCompleteLines(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if i := bytes.IndexByte(data, '\n'); i >= 0 {
		return i + 1, data[:i], nil
	}
	return 0, nil, nil
}

func mergeAssistant(s *Session, msg protocol.Message, blocks []protocol.Block, r *record, byID map[string]int, keys map[string]int) {
	mid := msg.ID
	if mid == "" {
		mid = r.UUID
		msg.ID = mid
	}
	// Merge chunks that share a message id and api block index.
	for i, b := range blocks {
		key := mid + ":raw:" + r.UUID + ":" + strconv.Itoa(i)
		if r.UUID == "" {
			key = mid + ":pos:" + strconv.Itoa(len(s.Messages)) + ":" + strconv.Itoa(i)
		}
		if r.APIBlockIdx != nil {
			key = mid + ":" + strconv.Itoa(*r.APIBlockIdx+i)
		}
		if idx, ok := keys[key]; ok && idx < len(s.Messages) {
			existing := &s.Messages[idx]
			if len(existing.Blocks) > 0 && len(b.Text) > len(existing.Blocks[0].Text) {
				existing.Blocks[0] = b
			}
			continue
		}
		keys[key] = len(s.Messages)
		s.Messages = append(s.Messages, protocol.Message{
			ID:          mid,
			Role:        "assistant",
			Timestamp:   msg.Timestamp,
			Blocks:      []protocol.Block{b},
			IsSidechain: msg.IsSidechain,
		})
	}
}

func convert(r record) (protocol.Message, []protocol.Block, string) {
	msg := protocol.Message{ID: r.Message.ID, Role: r.Message.Role, Timestamp: parseTime(r.Timestamp, time.Now()), IsSidechain: r.IsSidechain}
	if msg.ID == "" {
		msg.ID = r.UUID
	}
	if msg.Role == "" {
		msg.Role = "user"
	}
	raw := r.Message.Content
	if len(raw) == 0 {
		return msg, nil, ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		str = strings.TrimSpace(str)
		if str != "" {
			msg.Blocks = []protocol.Block{{Type: "text", Text: str}}
			return msg, msg.Blocks, str
		}
		return msg, nil, ""
	}
	var arr []rawBlock
	if json.Unmarshal(raw, &arr) != nil {
		return msg, nil, ""
	}
	var textParts []string
	for _, rb := range arr {
		switch rb.Type {
		case "text":
			if strings.TrimSpace(rb.Text) != "" {
				msg.Blocks = append(msg.Blocks, protocol.Block{Type: "text", Text: rb.Text})
				textParts = append(textParts, rb.Text)
			}
		case "thinking":
			if strings.TrimSpace(rb.Thinking) != "" {
				msg.Blocks = append(msg.Blocks, protocol.Block{Type: "thinking", Text: rb.Thinking})
			}
		case "tool_use":
			msg.Blocks = append(msg.Blocks, protocol.Block{Type: "tool_use", Name: rb.Name, Input: rb.Input, ToolID: rb.ID})
		case "tool_result":
			content := flattenContent(rb.Content)
			msg.Blocks = append(msg.Blocks, protocol.Block{Type: "tool_result", ToolID: rb.ToolUseID, Content: content, IsError: rb.IsError})
		}
	}
	return msg, msg.Blocks, strings.TrimSpace(strings.Join(textParts, "\n"))
}

func flattenContent(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var arr []rawBlock
	if json.Unmarshal(raw, &arr) == nil {
		var parts []string
		for _, b := range arr {
			if b.Type == "text" && b.Text != "" {
				parts = append(parts, b.Text)
			} else if b.Type != "" {
				parts = append(parts, "["+b.Type+"]")
			}
		}
		return strings.Join(parts, "\n")
	}
	return string(raw)
}

func parseTime(s string, fallback time.Time) int64 {
	if s == "" {
		return fallback.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UnixMilli()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli()
	}
	return fallback.UnixMilli()
}

func cleanTitle(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) > 72 {
		s = string(runes[:72]) + "…"
	}
	return s
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

// ValidID reports whether id is a safe session identifier (the same rule used
// when locating transcript files).
func ValidID(id string) bool { return safeID(id) }

func safeID(id string) bool {
	if id == "" || len(id) > 128 || id == "." || id == ".." {
		return false
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			continue
		}
		return false
	}
	return true
}
