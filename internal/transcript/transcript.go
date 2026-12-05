package transcript

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"neutrino/internal/protocol"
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
	matches, _ := filepath.Glob(filepath.Join(ProjectsDir(root), "*", id+".jsonl"))
	if len(matches) > 0 {
		return matches[0], nil
	}
	var found string
	err := filepath.WalkDir(ProjectsDir(root), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.TrimSuffix(d.Name(), ".jsonl") == id && strings.HasSuffix(d.Name(), ".jsonl") {
			found = path
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("transcript for session %s not found", id)
	}
	return found, nil
}

func ScanSessions(root string) ([]SessionMeta, error) {
	var out []SessionMeta
	err := filepath.WalkDir(ProjectsDir(root), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		sess, err := ParseFile(path)
		if err != nil || sess.Meta.ID == "" {
			return nil
		}
		out = append(out, sess.Meta)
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

func ParseFile(path string) (*Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, _ := f.Stat()
	fallbackTime := time.Now()
	if st != nil {
		fallbackTime = st.ModTime()
	}
	stem := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	s := &Session{Meta: SessionMeta{Path: path, ID: stem, LastActive: fallbackTime.UnixMilli()}}
	seenAssistant := map[string]int{}
	blockKeys := map[string]int{}
	titleSet := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		if len(strings.TrimSpace(string(line))) == 0 {
			continue
		}
		var r record
		if err := json.Unmarshal(line, &r); err != nil {
			continue
		}
		if r.SessionID != "" {
			s.Meta.ID = r.SessionID
		}
		if r.Cwd != "" && s.Meta.Cwd == "" {
			s.Meta.Cwd = r.Cwd
		}
		ts := parseTime(r.Timestamp, fallbackTime)
		if ts > s.Meta.LastActive {
			s.Meta.LastActive = ts
		}
		if r.AITitle != "" {
			s.Meta.Title = strings.TrimSpace(r.AITitle)
			titleSet = true
		}
		if r.Summary != "" && !titleSet {
			s.Meta.Title = strings.TrimSpace(r.Summary)
		}
		if r.LastPrompt != "" && s.Meta.Title == "" {
			s.Meta.Title = cleanTitle(r.LastPrompt)
		}
		if r.Message == nil || r.Type == "summary" || r.Type == "ai-title" {
			continue
		}
		msg, blocks, text := convert(r)
		if len(blocks) == 0 {
			continue
		}
		if msg.Role == "user" && s.Meta.FirstUser == "" && text != "" && !r.IsSidechain {
			s.Meta.FirstUser = text
			if !titleSet && s.Meta.Title == "" {
				s.Meta.Title = cleanTitle(text)
			}
		}
		if msg.Role == "assistant" {
			for _, b := range blocks {
				if b.Type == "text" && b.Text != "" {
					s.Meta.LastAssistant = b.Text
				}
			}
			mergeAssistant(s, msg, blocks, &r, seenAssistant, blockKeys)
			continue
		}
		s.Messages = append(s.Messages, msg)
	}
	if s.Meta.Title == "" {
		s.Meta.Title = "会话 " + shortID(s.Meta.ID)
	}
	s.Meta.MessageCount = len(s.Messages)
	return s, nil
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
