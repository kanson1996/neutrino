package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const DefaultHubListen = "127.0.0.1:8787"

type HubConfig struct {
	Listen          string   `json:"listen"`
	PublicURL       string   `json:"public_url"`
	Domain          string   `json:"domain,omitempty"`
	DataDir         string   `json:"data_dir"`
	AdminHash       string   `json:"admin_password_hash"`
	CookieSecret    string   `json:"cookie_secret"`
	VAPIDPublicKey  string   `json:"vapid_public_key"`
	VAPIDPrivateKey string   `json:"vapid_private_key"`
	BarkURL         string   `json:"bark_url,omitempty"`
	Owner           string   `json:"owner,omitempty"`
	TrustedProxies  []string `json:"trusted_proxies,omitempty"`
}

type NodeConfig struct {
	HubURL       string   `json:"hub_url"`
	NodeID       string   `json:"node_id"`
	Token        string   `json:"token"`
	Name         string   `json:"name"`
	DataDir      string   `json:"data_dir"`
	ClaudeBin    string   `json:"claude_bin"`
	ClaudeDir    string   `json:"claude_dir"`
	TmuxBin      string   `json:"tmux_bin"`
	HookListen   string   `json:"hook_listen"`
	HookToken    string   `json:"hook_token"`
	AllowedRoots []string `json:"allowed_roots"`
	AutoUpdate   bool     `json:"auto_update,omitempty"`
	// NotifyIncludeSummary opts in to putting Claude's summary (Stop) or the
	// hook message (Notification) into push notification bodies. It is off by
	// default because push payloads pass through third-party services.
	NotifyIncludeSummary bool `json:"notify_include_summary,omitempty"`
}

func ConfigDir() string {
	if v := os.Getenv("NEUTRINO_CONFIG_DIR"); v != "" {
		return v
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return filepath.Join(os.Getenv("HOME"), ".config")
	}
	return filepath.Join(d, "neutrino")
}

func DataDir() string {
	if v := os.Getenv("NEUTRINO_DATA_DIR"); v != "" {
		return v
	}
	d, err := os.UserHomeDir()
	if err != nil {
		d = os.Getenv("HOME")
	}
	return filepath.Join(d, ".local", "share", "neutrino")
}

func HubPath() string  { return filepath.Join(ConfigDir(), "hub.json") }
func NodePath() string { return filepath.Join(ConfigDir(), "node.json") }

func HomeDir() string {
	d, err := os.UserHomeDir()
	if err != nil {
		return os.Getenv("HOME")
	}
	return d
}

func ClaudeDirDefault() string {
	if v := os.Getenv("CLAUDE_CONFIG_DIR"); v != "" {
		return v
	}
	return filepath.Join(HomeDir(), ".claude")
}

func LoadHub(path string) (*HubConfig, error) {
	var c HubConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse hub config: %w", err)
	}
	if c.Listen == "" {
		c.Listen = DefaultHubListen
	}
	if c.Owner == "" {
		c.Owner = "default"
	}
	return &c, nil
}

func SaveHub(path string, c *HubConfig) error {
	return writeJSON(path, c)
}

func LoadNode(path string) (*NodeConfig, error) {
	var c NodeConfig
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse node config: %w", err)
	}
	if c.ClaudeBin == "" {
		c.ClaudeBin = "claude"
	}
	if c.ClaudeDir == "" {
		c.ClaudeDir = ClaudeDirDefault()
	}
	if c.TmuxBin == "" {
		c.TmuxBin = "tmux"
	}
	if c.HookListen == "" {
		c.HookListen = "unix:" + filepath.Join(c.DataDir, "hook.sock")
	}
	if c.DataDir == "" {
		c.DataDir = DataDir()
	}
	if c.Name == "" {
		c.Name, _ = os.Hostname()
	}
	return &c, nil
}

func SaveNode(path string, c *NodeConfig) error {
	return writeJSON(path, c)
}

func writeJSON(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// EnsureWithinRoots checks that path exists, is a directory and is inside one
// of the configured roots. An empty roots list falls back to the user's home.
// It performs a lexical check first, then resolves symlinks on both the root
// and the candidate so a symlink inside a root cannot point outside it.
func EnsureWithinRoots(path string, roots []string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("directory is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if len(roots) == 0 {
		roots = []string{HomeDir()}
	}
	absRoots := make([]string, 0, len(roots))
	lexical := false
	for _, root := range roots {
		r, err := filepath.Abs(root)
		if err != nil {
			continue
		}
		r = filepath.Clean(r)
		absRoots = append(absRoots, r)
		if withinRoot(r, abs) {
			lexical = true
		}
	}
	if !lexical {
		return "", fmt.Errorf("directory %s is outside allowed roots", abs)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("directory does not exist: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	resolved, err := resolvePath(abs)
	if err != nil {
		return "", fmt.Errorf("cannot resolve %s: %w", abs, err)
	}
	for _, root := range absRoots {
		realRoot, err := filepath.EvalSymlinks(root)
		if err != nil {
			continue
		}
		if withinRoot(realRoot, resolved) {
			return abs, nil
		}
	}
	return "", fmt.Errorf("directory %s is outside allowed roots", abs)
}

func withinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

// resolvePath canonicalizes path with EvalSymlinks. If the final components do
// not exist yet, it resolves the nearest existing parent and appends the
// remaining (cleaned) components.
func resolvePath(path string) (string, error) {
	p := filepath.Clean(path)
	var remainder []string
	for {
		real, err := filepath.EvalSymlinks(p)
		if err == nil {
			if len(remainder) > 0 {
				parts := append([]string{real}, remainder...)
				return filepath.Join(parts...), nil
			}
			return real, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", err
		}
		remainder = append([]string{filepath.Base(p)}, remainder...)
		p = parent
	}
}
