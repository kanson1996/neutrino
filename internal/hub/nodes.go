package hub

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

func (s *Server) handleEnrollCode(w http.ResponseWriter, r *http.Request) {
	code := auth.EnrollCode()
	expiry := time.Now().Add(10 * time.Minute)
	if err := s.st.SaveEnrollCode(auth.HashToken(code), expiry); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	base := s.baseURL(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":            code,
		"expires_at":      expiry.UnixMilli(),
		"install_command": fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --code %s", base, code),
	})
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	ip := s.clientIP(r)
	if !s.enrollLimiter.allow(ip) {
		w.Header().Set("Retry-After", strconv.Itoa(int(enrollWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, i18n.T(lang, "hub.err.too_many_enroll"))
		return
	}
	var req protocol.EnrollRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	ok, err := s.st.ConsumeEnrollCode(auth.HashToken(code))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		s.enrollLimiter.fail(ip)
		// Never log the attempted code: it is a credential.
		log.Printf("enroll: rejected invalid or expired code from %s", ip)
		writeError(w, http.StatusUnauthorized, i18n.T(lang, "hub.err.enroll_invalid"))
		return
	}
	s.enrollLimiter.succeed(ip)
	nodeID := auth.NewUUID()
	token := nodeID + "." + auth.RandomToken(32)
	rec := &store.NodeRecord{
		ID: nodeID, Name: defaultName(req.Name, req.Hostname), Hostname: req.Hostname,
		OS: req.OS, Arch: req.Arch, Version: req.Version,
		TokenHash: auth.HashToken(token), LastSeen: protocol.NowMillis(), CreatedAt: protocol.NowMillis(),
	}
	if err := s.st.PutNode(rec); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, protocol.EnrollResponse{
		NodeID: nodeID, Token: token, HubURL: s.baseURL(r),
	})
}

func (s *Server) handleNodeWS(w http.ResponseWriter, r *http.Request) {
	authz := r.Header.Get("Authorization")
	token := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
	node, err := s.nodeForToken(token)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	ws.SetReadLimit(64 << 20)
	s.reg.Serve(r.Context(), node.ID, ws)
}

func (s *Server) nodeForToken(token string) (*store.NodeRecord, error) {
	id, _, ok := strings.Cut(token, ".")
	if !ok || id == "" {
		return nil, fmt.Errorf("invalid token")
	}
	node, err := s.st.GetNode(id)
	if err != nil {
		return nil, err
	}
	if subtle.ConstantTimeCompare([]byte(node.TokenHash), []byte(auth.HashToken(token))) != 1 {
		return nil, fmt.Errorf("invalid token")
	}
	return node, nil
}

// nodePersistInterval throttles durable NodeRecord writes. Heartbeats arrive
// every 15s, but almost all of them only refresh LastSeen/metrics that the UI
// already reads from the live registry; fsyncing the node bucket every 15s is
// pure write amplification.
const nodePersistInterval = time.Minute

type nodePersistThrottle struct {
	mu       sync.Mutex
	last     map[string]time.Time
	interval time.Duration
	now      func() time.Time
}

func newNodePersistThrottle() *nodePersistThrottle {
	return &nodePersistThrottle{last: map[string]time.Time{}, interval: nodePersistInterval, now: time.Now}
}

func (t *nodePersistThrottle) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// allow reports whether this hello should be persisted. The first hello after
// startup (or after forget) always wins so a newly enrolled node is durable
// immediately.
func (t *nodePersistThrottle) allow(nodeID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.clock()
	for id, at := range t.last {
		if now.Sub(at) >= t.interval {
			delete(t.last, id)
		}
	}
	if at, ok := t.last[nodeID]; ok && now.Sub(at) < t.interval {
		return false
	}
	t.last[nodeID] = now
	return true
}

func (t *nodePersistThrottle) forget(nodeID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.last, nodeID)
}

func (s *Server) handleNodeHello(nodeID string, hello protocol.NodeHello) {
	node, err := s.st.GetNode(nodeID)
	if err != nil {
		// The node record was removed while its socket was still open.
		s.nodeWrites.forget(nodeID)
		s.updates.forgetPushed(nodeID)
		return
	}
	node.Name = defaultName(hello.Name, node.Name)
	node.Hostname = hello.Hostname
	node.OS = hello.OS
	node.Arch = hello.Arch
	node.Version = hello.Version
	node.AutoUpdate = hello.AutoUpdate
	node.Metrics = hello.Metrics
	node.LastSeen = protocol.NowMillis()
	if s.nodeWrites.allow(nodeID) {
		if err := s.st.PutNode(node); err != nil {
			log.Printf("persist node %s: %v", nodeID, err)
		}
	}
	if hello.AutoUpdate {
		go s.pushNodeUpdate(nodeID, hello)
	}
	// Hello arrives again after every reconnect and, as a heartbeat, every 15s.
	// Re-sending the language here means a node that missed a broadcast (or
	// reconnected after one) converges without extra state on the hub.
	_ = s.reg.Send(nodeID, &protocol.Envelope{Type: "lang", Lang: s.Lang()})
}

func (s *Server) handleNodeEvent(nodeID string, env *protocol.Envelope) {
	if env.Event != "notification" {
		return
	}
	var note protocol.Notification
	if err := json.Unmarshal(env.Data, &note); err != nil {
		return
	}
	note.NodeID = nodeID
	if note.NodeName == "" {
		if node, err := s.st.GetNode(nodeID); err == nil {
			note.NodeName = node.Name
		}
	}
	if note.Kind == "done" || note.Kind == "idle" {
		if recent, _ := s.st.RecentNotification(nodeID, note.SessionID, note.Kind, 45*time.Second); recent {
			return
		}
	}
	if err := s.st.PutNotification(&note); err != nil {
		return
	}
	go s.push.Notify(note)
}

func (s *Server) handleNodeTerminal(nodeID string, env *protocol.Envelope) {
	s.streams.handleFromNode(nodeID, env)
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	base := s.baseURL(r)
	script := fmt.Sprintf(`#!/bin/sh
set -eu
HUB='%s'
CODE=''
AUTO=0
while [ $# -gt 0 ]; do
  case "$1" in
    --code) CODE="${2:-}"; shift 2 ;;
    --hub) HUB="${2:-}"; shift 2 ;;
    --auto-update) AUTO=1; shift ;;
    *) shift ;;
  esac
done
if [ -z "$CODE" ]; then
  echo "usage: install.sh --code <enrollment-code>" >&2
  exit 1
fi
OS=$(uname -s | tr '[:upper:]' '[:lower:]')
ARCH=$(uname -m)
case "$ARCH" in x86_64|amd64) ARCH=amd64 ;; arm64|aarch64) ARCH=arm64 ;; esac
BIN="$HOME/.local/bin/neu"
mkdir -p "$(dirname "$BIN")"
echo "downloading neutrino for $OS/$ARCH ..."
if ! curl -fsSL "$HUB/download/neu?os=$OS&arch=$ARCH" -o "$BIN"; then
  rm -f "$BIN"
  echo "this hub does not carry a $OS/$ARCH binary." >&2
  echo "on the hub host run 'make dist' and put dist/ next to the neu binary (or in its data dir / NEUTRINO_DIST_DIR), then retry." >&2
  exit 1
fi
chmod 700 "$BIN"
if ! "$BIN" version >/dev/null 2>&1; then
  rm -f "$BIN"
  echo "the downloaded binary cannot run on this machine ($OS/$ARCH)." >&2
  exit 1
fi
if [ "$AUTO" = "1" ]; then
  "$BIN" node join --hub "$HUB" --code "$CODE" --name "$(hostname)" --auto-update
else
  "$BIN" node join --hub "$HUB" --code "$CODE" --name "$(hostname)"
fi
"$BIN" hooks install --settings "$HOME/.claude/settings.json" --config "$HOME/.config/neutrino/node.json" || true
echo
echo "installed: $BIN"
if command -v systemctl >/dev/null 2>&1 && [ "$(uname -s)" = "Linux" ]; then
  mkdir -p "$HOME/.config/systemd/user"
  cat > "$HOME/.config/systemd/user/neu-node.service" <<EOF
[Unit]
Description=neutrino node
After=network-online.target

[Service]
ExecStart=$BIN node serve
Restart=always
RestartSec=3

[Install]
WantedBy=default.target
EOF
  systemctl --user daemon-reload || true
  systemctl --user enable --now neu-node.service || true
  loginctl enable-linger "$USER" >/dev/null 2>&1 || true
  echo "node service enabled (systemd user)."
else
  echo "start it with: $BIN node serve"
fi
`, base)
	w.Header().Set("Content-Type", "text/x-shellscript; charset=utf-8")
	_, _ = w.Write([]byte(script))
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	osName := r.URL.Query().Get("os")
	arch := r.URL.Query().Get("arch")
	if osName != "" && osName != "linux" && osName != "darwin" {
		http.Error(w, "unsupported os", http.StatusBadRequest)
		return
	}
	if arch != "" && arch != "amd64" && arch != "arm64" {
		http.Error(w, "unsupported arch", http.StatusBadRequest)
		return
	}
	if arch == "" {
		arch = runtime.GOARCH
	}
	exe, err := os.Executable()
	if err != nil {
		http.Error(w, "binary unavailable", http.StatusInternalServerError)
		return
	}
	if osName != "" && (osName != runtime.GOOS || arch != runtime.GOARCH) {
		if p := s.findDistBinary(osName, arch, exe); p != "" {
			http.ServeFile(w, r, p)
			return
		}
		http.Error(w, fmt.Sprintf("this hub does not carry a %s/%s binary; build it with `make dist` and put dist/neu-%s-%s next to the neu binary or in %s", osName, arch, osName, arch, filepath.Join(s.cfg.DataDir, "dist")), http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="neu"`)
	http.ServeFile(w, r, exe)
}

// findDistBinary looks for a cross-compiled node binary. `make dist` output can
// live next to the hub binary, in its data dir, or in NEUTRINO_DIST_DIR.
func (s *Server) findDistBinary(osName, arch, exe string) string {
	name := "neu-" + osName + "-" + arch
	var dirs []string
	if v := strings.TrimSpace(os.Getenv("NEUTRINO_DIST_DIR")); v != "" {
		dirs = append(dirs, v)
	}
	if exe != "" {
		dir := filepath.Dir(exe)
		dirs = append(dirs, filepath.Join(dir, "dist"), filepath.Join(dir, "..", "dist"), dir)
	}
	if s.cfg != nil && s.cfg.DataDir != "" {
		dirs = append(dirs, filepath.Join(s.cfg.DataDir, "dist"))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, filepath.Join(wd, "dist"))
	}
	seen := make(map[string]bool, len(dirs))
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		p := filepath.Join(dir, name)
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	return ""
}

func defaultName(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return "node"
}
