package tmux

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

type Client struct {
	Bin string
}

func New(bin string) *Client {
	if bin == "" {
		bin = "tmux"
	}
	return &Client{Bin: bin}
}

func (c *Client) NewSession(name, cwd, command string) error {
	cmd := exec.Command(c.Bin, "new-session", "-d", "-s", name, "-c", cwd, command)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tmux new-session: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (c *Client) HasSession(name string) bool {
	return exec.Command(c.Bin, "has-session", "-t", name).Run() == nil
}

func (c *Client) ListSessions() ([]string, error) {
	out, err := exec.Command(c.Bin, "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		if strings.Contains(string(out), "no server running") || strings.Contains(err.Error(), "exit status 1") {
			// tmux exits 1 when no server exists; this is not a failure for us.
			return nil, nil
		}
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

func (c *Client) KillSession(name string) error {
	cmd := exec.Command(c.Bin, "kill-session", "-t", name)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("tmux kill-session: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (c *Client) Capture(name string, escape bool, lines int) (string, error) {
	if lines <= 0 {
		lines = 300
	}
	args := []string{"capture-pane", "-p", "-S", "-" + strconv.Itoa(lines), "-t", name}
	if escape {
		args = append(args, "-e")
	}
	out, err := exec.Command(c.Bin, args...).Output()
	if err != nil {
		return "", fmt.Errorf("tmux capture-pane: %w", err)
	}
	return string(out), nil
}

func (c *Client) SendText(name, text string) error {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return c.SendKey(name, "Enter")
	}
	buf := "neu-" + strconv.FormatInt(int64(len(text)), 10) + "-" + sanitizeName(name)
	load := exec.Command(c.Bin, "load-buffer", "-b", buf, "-")
	load.Stdin = strings.NewReader(text)
	var stderr bytes.Buffer
	load.Stderr = &stderr
	if err := load.Run(); err != nil {
		return fmt.Errorf("tmux load-buffer: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	if out, err := exec.Command(c.Bin, "paste-buffer", "-p", "-d", "-b", buf, "-t", name).CombinedOutput(); err != nil {
		return fmt.Errorf("tmux paste-buffer: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return c.SendKey(name, "Enter")
}

func (c *Client) SendKey(name, key string) error {
	k, ok := normalizeKey(key)
	if !ok {
		return fmt.Errorf("unsupported key %q", key)
	}
	out, err := exec.Command(c.Bin, "send-keys", "-t", name, k).CombinedOutput()
	if err != nil {
		return fmt.Errorf("tmux send-keys: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (c *Client) PaneInfo(name string) (dead bool, code int, err error) {
	out, err := exec.Command(c.Bin, "list-panes", "-t", name, "-F", "#{pane_dead}\t#{pane_dead_status}").Output()
	if err != nil {
		return false, 0, err
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	parts := strings.SplitN(line, "\t", 2)
	dead = parts[0] == "1"
	if len(parts) > 1 && parts[1] != "" {
		code, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	return dead, code, nil
}

func (c *Client) Resize(name string, cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	// resize-window is best effort; older tmux versions may not support it.
	_ = exec.Command(c.Bin, "resize-window", "-t", name, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows)).Run()
	return nil
}

func normalizeKey(key string) (string, bool) {
	key = strings.TrimSpace(key)
	allowed := map[string]string{
		"Enter": "Enter", "Escape": "Escape", "Esc": "Escape", "Tab": "Tab",
		"Up": "Up", "Down": "Down", "Left": "Left", "Right": "Right",
		"BSpace": "BSpace", "Space": "Space", "PageUp": "PageUp", "PageDown": "PageDown",
		"C-c": "C-c", "C-d": "C-d", "C-z": "C-z", "C-l": "C-l",
		"y": "y", "n": "n", "Y": "Y", "N": "N",
	}
	if k, ok := allowed[key]; ok {
		return k, true
	}
	if len(key) == 1 && strings.Contains("0123456789", key) {
		return key, true
	}
	return "", false
}

func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Quote returns a POSIX shell-safe single-quoted argument.
func Quote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}

var ErrNoSession = errors.New("tmux session not found")
