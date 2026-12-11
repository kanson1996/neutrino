package node

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

type HookInput struct {
	HookEventName  string          `json:"hook_event_name"`
	SessionID      string          `json:"session_id"`
	TranscriptPath string          `json:"transcript_path"`
	Cwd            string          `json:"cwd"`
	Message        string          `json:"message"`
	ToolName       string          `json:"tool_name"`
	ToolInput      json.RawMessage `json:"tool_input"`
}

var hookEvents = []string{
	"SessionStart", "UserPromptSubmit", "Notification", "Stop", "SessionEnd", "PreToolUse", "PostToolUse",
}

const hookMarker = "neutrino-hook-v1"

func (m *Manager) HandleHook(h HookInput) *protocol.Notification {
	sid := h.SessionID
	if sid == "" && h.TranscriptPath != "" {
		sid = strings.TrimSuffix(filepath.Base(h.TranscriptPath), ".jsonl")
	}
	if sid == "" {
		return nil
	}
	lang := m.Lang()
	status := ""
	kind := ""
	title := ""
	body := ""
	switch h.HookEventName {
	case "SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse":
		status = protocol.StatusRunning
	case "Notification":
		if looksLikePermission(h.Message) {
			status = protocol.StatusWaiting
			kind = "permission"
			title = i18n.T(lang, "node.hook.permission_title")
			body = i18n.T(lang, "node.hook.permission_body")
		} else {
			status = protocol.StatusIdle
			kind = "idle"
			title = i18n.T(lang, "node.hook.idle_title")
			body = i18n.T(lang, "node.hook.idle_body")
		}
		// Notification bodies pass through browser push services. Keep the
		// default generic; only include Claude's message with an explicit
		// node-side opt-in.
		if m.cfg.NotifyIncludeSummary {
			if msg := strings.TrimSpace(h.Message); msg != "" {
				body = msg
			}
		}
	case "Stop":
		status = protocol.StatusIdle
		kind = "done"
		title = i18n.T(lang, "node.hook.done_title")
		body = i18n.T(lang, "node.hook.done_body")
		if m.cfg.NotifyIncludeSummary {
			if summary := m.LastAssistantText(sid); summary != "" {
				body = summary
			}
		}
	case "SessionEnd":
		status = protocol.StatusEnded
	}
	m.setStatus(sid, status)
	if kind == "" {
		return nil
	}
	n := &protocol.Notification{
		ID:        fmt.Sprintf("%d-%s", protocol.NowMillis(), newUUID()[:8]),
		NodeID:    m.cfg.NodeID,
		NodeName:  m.cfg.Name,
		SessionID: sid,
		Kind:      kind,
		Title:     title,
		Body:      body,
		CreatedAt: protocol.NowMillis(),
	}
	if info, ok := m.SessionInfo(sid); ok {
		n.SessionTitle = info.Title
	}
	if kind == "permission" {
		n.Options = m.PaneOptions(sid)
	}
	return n
}

func looksLikePermission(msg string) bool {
	s := strings.ToLower(msg)
	for _, word := range []string{"permission", "approve", "approval", "allow", "needs your", "waiting for your"} {
		if strings.Contains(s, word) {
			return true
		}
	}
	return false
}

func HooksPath() string {
	return filepath.Join(config.ClaudeDirDefault(), "settings.json")
}

func InstallHooks(neuBin, nodeConfigPath, settingsPath string) (string, bool, error) {
	if settingsPath == "" {
		settingsPath = HooksPath()
	}
	root := map[string]any{}
	if b, err := os.ReadFile(settingsPath); err == nil && len(bytes.TrimSpace(b)) > 0 {
		if err := json.Unmarshal(b, &root); err != nil {
			return "", false, fmt.Errorf("existing settings are not valid JSON: %w", err)
		}
	} else if err != nil && !os.IsNotExist(err) {
		return "", false, err
	}
	hooks, _ := root["hooks"].(map[string]any)
	if hooks == nil {
		hooks = map[string]any{}
		root["hooks"] = hooks
	}
	command := hookCommand(neuBin, nodeConfigPath)
	changed := false
	for _, event := range hookEvents {
		groups, _ := hooks[event].([]any)
		if hasHookMarker(groups) {
			continue
		}
		group := map[string]any{
			"hooks": []any{
				map[string]any{"type": "command", "command": command},
			},
		}
		hooks[event] = append(groups, group)
		changed = true
	}
	if !changed {
		return settingsPath, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(settingsPath), 0o700); err != nil {
		return "", false, err
	}
	var backup string
	if b, err := os.ReadFile(settingsPath); err == nil {
		backup = settingsPath + ".neutrino-backup-" + time.Now().Format("20060102-150405")
		if err := os.WriteFile(backup, b, 0o600); err != nil {
			return "", false, err
		}
	}
	if err := writeSettings(settingsPath, root); err != nil {
		return "", false, err
	}
	return settingsPath, true, nil
}

func UninstallHooks(settingsPath string) (bool, error) {
	if settingsPath == "" {
		settingsPath = HooksPath()
	}
	b, err := os.ReadFile(settingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	var root map[string]any
	if err := json.Unmarshal(b, &root); err != nil {
		return false, err
	}
	hooks, _ := root["hooks"].(map[string]any)
	if hooks == nil {
		return false, nil
	}
	changed := false
	for _, event := range hookEvents {
		groups, _ := hooks[event].([]any)
		var kept []any
		for _, g := range groups {
			if hookGroupHasMarker(g) {
				changed = true
				continue
			}
			kept = append(kept, g)
		}
		if len(kept) == 0 {
			delete(hooks, event)
		} else {
			hooks[event] = kept
		}
	}
	if !changed {
		return false, nil
	}
	return true, writeSettings(settingsPath, root)
}

func hookCommand(neuBin, nodeConfigPath string) string {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	cmd := quote(neuBin) + " hook --marker " + hookMarker
	if nodeConfigPath != "" {
		cmd += " --config " + quote(nodeConfigPath)
	}
	return cmd
}

func hasHookMarker(groups []any) bool {
	for _, g := range groups {
		if hookGroupHasMarker(g) {
			return true
		}
	}
	return false
}

func hookGroupHasMarker(g any) bool {
	m, ok := g.(map[string]any)
	if !ok {
		return false
	}
	arr, _ := m["hooks"].([]any)
	for _, h := range arr {
		hm, ok := h.(map[string]any)
		if !ok {
			continue
		}
		if cmd, _ := hm["command"].(string); strings.Contains(cmd, hookMarker) {
			return true
		}
	}
	return false
}

func writeSettings(path string, root map[string]any) error {
	b, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
