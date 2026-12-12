package protocol

import (
	"encoding/json"
	"time"
)

// Version and Commit are set at build time via -ldflags. Release binaries get
// the git tag (e.g. v0.2.0); plain `go build` stays "dev".
var (
	Version = "dev"
	Commit  = ""
)

const (
	StatusRunning  = "running"
	StatusWaiting  = "waiting"
	StatusIdle     = "idle"
	StatusEnded    = "ended"
	StatusFailed   = "failed"
	StatusOffline  = "offline"
	StatusUnknown  = "unknown"
	SourceNeutrino = "neutrino"
	SourceNative   = "native"
)

type Metrics struct {
	Hostname  string `json:"hostname,omitempty"`
	OS        string `json:"os,omitempty"`
	Arch      string `json:"arch,omitempty"`
	Version   string `json:"version,omitempty"`
	ClaudeVer string `json:"claude_version,omitempty"`
	Load1     string `json:"load1,omitempty"`
	CPUCount  int    `json:"cpu_count,omitempty"`
	MemTotal  uint64 `json:"mem_total,omitempty"`
	MemUsed   uint64 `json:"mem_used,omitempty"`
	DiskTotal uint64 `json:"disk_total,omitempty"`
	DiskUsed  uint64 `json:"disk_used,omitempty"`
	GPU       string `json:"gpu,omitempty"`
	Sessions  int    `json:"sessions,omitempty"`
	// NotifyDropped counts notifications lost because the node's outbound
	// queue was full; it lets the hub surface silent event loss.
	NotifyDropped uint64 `json:"notify_dropped,omitempty"`
}

type NodeHello struct {
	NodeID     string  `json:"node_id"`
	Name       string  `json:"name"`
	Hostname   string  `json:"hostname"`
	OS         string  `json:"os"`
	Arch       string  `json:"arch"`
	Version    string  `json:"version"`
	AutoUpdate bool    `json:"auto_update,omitempty"`
	Metrics    Metrics `json:"metrics"`
}

type SessionInfo struct {
	ID             string `json:"id"`
	NodeID         string `json:"node_id,omitempty"`
	Cwd            string `json:"cwd"`
	Title          string `json:"title"`
	Status         string `json:"status"`
	Source         string `json:"source,omitempty"`
	Model          string `json:"model,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	LastActive     int64  `json:"last_active"`
	CreatedAt      int64  `json:"created_at,omitempty"`
	Attachable     bool   `json:"attachable"`
	Live           bool   `json:"live"`
	// Resumable reports whether Claude has a transcript to resume. Sessions
	// that died before Claude wrote anything cannot be resumed.
	Resumable bool `json:"resumable"`
}

type Block struct {
	Type    string          `json:"type"`
	Text    string          `json:"text,omitempty"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	ToolID  string          `json:"tool_id,omitempty"`
	IsError bool            `json:"is_error,omitempty"`
	Content string          `json:"content,omitempty"`
}

type Message struct {
	ID          string  `json:"id"`
	Role        string  `json:"role"`
	Timestamp   int64   `json:"timestamp"`
	Blocks      []Block `json:"blocks"`
	IsSidechain bool    `json:"is_sidechain,omitempty"`
}

type ApprovalOption struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type PaneResult struct {
	Text    string           `json:"text"`
	Options []ApprovalOption `json:"options,omitempty"`
}

type Notification struct {
	ID           string           `json:"id"`
	NodeID       string           `json:"node_id,omitempty"`
	NodeName     string           `json:"node_name,omitempty"`
	SessionID    string           `json:"session_id"`
	SessionTitle string           `json:"session_title,omitempty"`
	Kind         string           `json:"kind"`
	Title        string           `json:"title"`
	Body         string           `json:"body"`
	Options      []ApprovalOption `json:"options,omitempty"`
	CreatedAt    int64            `json:"created_at"`
	Read         bool             `json:"read"`
}

type CreateSessionParams struct {
	Cwd            string `json:"cwd"`
	Title          string `json:"title,omitempty"`
	Model          string `json:"model,omitempty"`
	PermissionMode string `json:"permission_mode,omitempty"`
	Prompt         string `json:"prompt,omitempty"`
}

type InputParams struct {
	Text string `json:"text"`
}

type KeyParams struct {
	Key string `json:"key"`
}

type MessagesParams struct {
	Limit int `json:"limit,omitempty"`
}

type DigestParams struct {
	From string `json:"from"`
	To   string `json:"to"`
	// FromMS/ToMS are explicit Unix-millisecond boundaries for the requested
	// day, computed by the hub in its own timezone. They take precedence over
	// From/To so nodes in another timezone report the hub's day, not theirs.
	// Older nodes ignore them and fall back to local-date parsing.
	FromMS *int64 `json:"from_ms,omitempty"`
	ToMS   *int64 `json:"to_ms,omitempty"`
}

type ReportParams struct {
	Prompt     string `json:"prompt"`
	Model      string `json:"model,omitempty"`
	TimeoutSec int    `json:"timeout_sec,omitempty"`
}

type ReportResult struct {
	Markdown string `json:"markdown"`
	NodeID   string `json:"node_id,omitempty"`
	NodeName string `json:"node_name,omitempty"`
	Model    string `json:"model,omitempty"`
}

type UpgradeParams struct {
	Version string `json:"version,omitempty"`
}

type UpgradeResult struct {
	Version string `json:"version"`
}

type ToolFact struct {
	Name string `json:"name"`
	Info string `json:"info,omitempty"`
}

type SessionDigest struct {
	SessionID   string     `json:"session_id"`
	Cwd         string     `json:"cwd"`
	Title       string     `json:"title"`
	UserPrompts []string   `json:"user_prompts,omitempty"`
	Summaries   []string   `json:"summaries,omitempty"`
	Tools       []ToolFact `json:"tools,omitempty"`
	Files       []string   `json:"files,omitempty"`
	Commands    []string   `json:"commands,omitempty"`
	Errors      []string   `json:"errors,omitempty"`
	GitLog      []string   `json:"git_log,omitempty"`
	GitDiffstat string     `json:"git_diffstat,omitempty"`
}

type DigestResult struct {
	NodeID   string          `json:"node_id"`
	NodeName string          `json:"node_name"`
	Sessions []SessionDigest `json:"sessions"`
	Warnings []string        `json:"warnings,omitempty"`
}

type EnrollRequest struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Hostname string `json:"hostname"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Version  string `json:"version"`
}

type EnrollResponse struct {
	NodeID string `json:"node_id"`
	Token  string `json:"token"`
	HubURL string `json:"hub_url"`
}

type NodeSummary struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	Hostname string         `json:"hostname,omitempty"`
	OS       string         `json:"os,omitempty"`
	Arch     string         `json:"arch,omitempty"`
	Version  string         `json:"version,omitempty"`
	Online   bool           `json:"online"`
	LastSeen int64          `json:"last_seen"`
	Metrics  Metrics        `json:"metrics,omitempty"`
	Counts   map[string]int `json:"counts,omitempty"`
	Sessions []SessionInfo  `json:"sessions,omitempty"`
}

type SummaryResponse struct {
	Nodes      []NodeSummary `json:"nodes"`
	Recent     []SessionInfo `json:"recent"`
	ServerTime int64         `json:"server_time"`
}

// Envelope is used on both hub<->node and hub<->browser websockets.
type Envelope struct {
	Type      string          `json:"type"`
	ID        string          `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	Event     string          `json:"event,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
	Stream    string          `json:"stream,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	Cols      int             `json:"cols,omitempty"`
	Rows      int             `json:"rows,omitempty"`
	Payload   []byte          `json:"payload,omitempty"`
	Lang      string          `json:"lang,omitempty"`
}

type TerminalClientMessage struct {
	Type    string `json:"type"` // input | resize
	Payload []byte `json:"payload,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
}

const (
	MethodListSessions  = "list_sessions"
	MethodCreateSession = "create_session"
	MethodResumeSession = "resume_session"
	MethodMessages      = "messages"
	MethodInput         = "input"
	MethodKey           = "key"
	MethodStop          = "stop"
	MethodPane          = "pane"
	MethodDigest        = "digest"
	MethodReport        = "report"
	MethodUpgrade       = "upgrade"
	MethodMetrics       = "metrics"
	MethodPing          = "ping"
)

func NowMillis() int64 { return time.Now().UnixMilli() }
