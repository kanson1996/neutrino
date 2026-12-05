package hub

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/coder/websocket"

	"neutrino/internal/auth"
	"neutrino/internal/protocol"
	"neutrino/internal/store"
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
	var req protocol.EnrollRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	code := strings.ToUpper(strings.TrimSpace(req.Code))
	ok, err := s.st.ConsumeEnrollCode(auth.HashToken(code))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		writeError(w, http.StatusUnauthorized, "enrollment code is invalid or expired")
		return
	}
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

func (s *Server) handleNodeHello(nodeID string, hello protocol.NodeHello) {
	node, err := s.st.GetNode(nodeID)
	if err != nil {
		return
	}
	node.Name = defaultName(hello.Name, node.Name)
	node.Hostname = hello.Hostname
	node.OS = hello.OS
	node.Arch = hello.Arch
	node.Version = hello.Version
	node.Metrics = hello.Metrics
	node.LastSeen = protocol.NowMillis()
	_ = s.st.PutNode(node)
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
while [ $# -gt 0 ]; do
  case "$1" in
    --code) CODE="${2:-}"; shift 2 ;;
    --hub) HUB="${2:-}"; shift 2 ;;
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
curl -fsSL "$HUB/download/neu?os=$OS&arch=$ARCH" -o "$BIN"
chmod 700 "$BIN"
"$BIN" node join --hub "$HUB" --code "$CODE" --name "$(hostname)"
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
	exe, err := os.Executable()
	if err != nil {
		http.Error(w, "binary unavailable", http.StatusInternalServerError)
		return
	}
	if osName != "" && (osName != runtime.GOOS || (arch != "" && arch != runtime.GOARCH)) {
		candidates := []string{
			filepath.Join(filepath.Dir(exe), "dist", "neu-"+osName+"-"+arch),
			filepath.Join(filepath.Dir(exe), "..", "dist", "neu-"+osName+"-"+arch),
			filepath.Join(filepath.Dir(exe), "neu-"+osName+"-"+arch),
		}
		for _, p := range candidates {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				http.ServeFile(w, r, p)
				return
			}
		}
		http.Error(w, "this hub does not carry a "+osName+"/"+arch+" binary; build one with make dist", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="neu"`)
	http.ServeFile(w, r, exe)
}

func defaultName(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return "node"
}
