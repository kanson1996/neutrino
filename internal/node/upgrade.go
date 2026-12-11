package node

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/update"
)

// handleUpdatePush is called when the hub announces a newer version for
// auto-update nodes.
func (n *Node) handleUpdatePush(env *protocol.Envelope) {
	if !n.cfg.AutoUpdate {
		return
	}
	var p protocol.UpgradeParams
	if err := json.Unmarshal(env.Data, &p); err != nil {
		return
	}
	go func() {
		if _, err := n.upgrade(p.Version); err != nil {
			log.Printf("auto update to %s failed: %v", p.Version, err)
		}
	}()
}

// Upgrade downloads the node binary the hub carries for this platform, checks
// its version, swaps it in and re-execs after the RPC response is flushed.
func (n *Node) Upgrade(p protocol.UpgradeParams) (protocol.UpgradeResult, error) {
	return n.upgrade(p.Version)
}

func (n *Node) upgrade(want string) (protocol.UpgradeResult, error) {
	want = strings.TrimSpace(want)
	if want == "" {
		return protocol.UpgradeResult{}, fmt.Errorf("%s", i18n.T(n.mgr.Lang(), "node.upgrade.empty_target"))
	}
	if !n.upgrading.CompareAndSwap(false, true) {
		return protocol.UpgradeResult{}, fmt.Errorf("%s", i18n.T(n.mgr.Lang(), "node.upgrade.in_progress"))
	}
	ok := false
	defer func() {
		if !ok {
			n.upgrading.Store(false)
		}
	}()
	exe, err := os.Executable()
	if err != nil {
		return protocol.UpgradeResult{}, err
	}
	tmp := exe + ".new"
	_ = os.Remove(tmp)
	url := strings.TrimRight(n.cfg.HubURL, "/") + "/download/neu?os=" + runtime.GOOS + "&arch=" + runtime.GOARCH
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := update.DownloadLang(ctx, nil, url, tmp, "", n.mgr.Lang()); err != nil {
		_ = os.Remove(tmp)
		return protocol.UpgradeResult{}, fmt.Errorf("%s", i18n.T(n.mgr.Lang(), "node.upgrade.download_failed", err))
	}
	if _, err := update.InstallLang(tmp, want, n.mgr.Lang()); err != nil {
		_ = os.Remove(tmp)
		return protocol.UpgradeResult{}, fmt.Errorf("%s", i18n.T(n.mgr.Lang(), "node.upgrade.install_failed", err))
	}
	ok = true
	n.scheduleRestart()
	return protocol.UpgradeResult{Version: want}, nil
}

// scheduleRestart replaces the process image with the freshly installed binary
// once the RPC reply has been written.
func (n *Node) scheduleRestart() {
	time.AfterFunc(800*time.Millisecond, func() {
		log.Printf("node upgraded, restarting")
		if err := update.ReExec(); err != nil {
			log.Printf("re-exec failed, restart neu node manually: %v", err)
			n.upgrading.Store(false)
		}
	})
}
