package tmux

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

const defaultTimeout = 10 * time.Second

type Client struct {
	Bin string
	// Timeout bounds every tmux invocation. A stuck tmux server must not pin a
	// node request goroutine forever; tests lower it to keep failures fast.
	Timeout time.Duration
}

func New(bin string) *Client {
	if bin == "" {
		bin = "tmux"
	}
	return &Client{Bin: bin, Timeout: defaultTimeout}
}

func (c *Client) timeout() time.Duration {
	if c.Timeout <= 0 {
		return defaultTimeout
	}
	return c.Timeout
}

func (c *Client) command(args ...string) (*exec.Cmd, context.Context, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout())
	return exec.CommandContext(ctx, c.Bin, args...), ctx, cancel
}

// commandError turns a failed command into a readable error, distinguishing a
// timeout from an ordinary tmux failure.
func (c *Client) commandError(op string, err error, ctx context.Context, stderr string) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("tmux %s: timed out after %s", op, c.timeout())
	}
	var exitErr *exec.ExitError
	if stderr == "" && errors.As(err, &exitErr) {
		stderr = string(exitErr.Stderr)
	}
	if s := strings.TrimSpace(stderr); s != "" {
		return fmt.Errorf("tmux %s: %v: %s", op, err, s)
	}
	return fmt.Errorf("tmux %s: %w", op, err)
}

func (c *Client) NewSession(name, cwd, command string) error {
	cmd, ctx, cancel := c.command("new-session", "-d", "-s", name, "-c", cwd, command)
	defer cancel()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return c.commandError("new-session", err, ctx, stderr.String())
	}
	return nil
}

func (c *Client) HasSession(name string) bool {
	cmd, _, cancel := c.command("has-session", "-t", name)
	defer cancel()
	return cmd.Run() == nil
}

// ListSessions returns the names of all sessions on the tmux server. It is used
// to detect name collisions before creating a session. When no server is
// running tmux exits 1 and writes "no server running" to stderr; that is an
// empty list, not an error. Any other failure is returned.
func (c *Client) ListSessions() ([]string, error) {
	cmd, ctx, cancel := c.command("list-sessions", "-F", "#{session_name}")
	defer cancel()
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && noServerRunning(stderr.String()) {
			return nil, nil
		}
		return nil, c.commandError("list-sessions", err, ctx, stderr.String())
	}
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			names = append(names, line)
		}
	}
	return names, nil
}

func noServerRunning(stderr string) bool {
	low := strings.ToLower(stderr)
	if strings.Contains(low, "no server running") || strings.Contains(low, "no sessions") {
		return true
	}
	// Linux tmux says "no server running"; macOS reports the missing socket as
	// "error connecting to ... (No such file or directory)". Only treat that
	// specific class as "no server", never a permission or path-length error.
	if strings.Contains(low, "error connecting to") {
		return strings.Contains(low, "no such file or directory") ||
			strings.Contains(low, "connection refused") ||
			strings.Contains(low, "connection reset by peer")
	}
	return false
}

func (c *Client) KillSession(name string) error {
	cmd, ctx, cancel := c.command("kill-session", "-t", name)
	defer cancel()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return c.commandError("kill-session", err, ctx, stderr.String())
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
	cmd, ctx, cancel := c.command(args...)
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return "", c.commandError("capture-pane", err, ctx, "")
	}
	return string(out), nil
}

func (c *Client) SendText(name, text string) error {
	text = strings.TrimRight(text, "\r\n")
	if text == "" {
		return c.SendKey(name, "Enter")
	}
	buf := "neu-" + strconv.FormatInt(int64(len(text)), 10) + "-" + sanitizeName(name)
	load, loadCtx, loadCancel := c.command("load-buffer", "-b", buf, "-")
	defer loadCancel()
	load.Stdin = strings.NewReader(text)
	var stderr bytes.Buffer
	load.Stderr = &stderr
	if err := load.Run(); err != nil {
		return c.commandError("load-buffer", err, loadCtx, stderr.String())
	}
	paste, pasteCtx, pasteCancel := c.command("paste-buffer", "-p", "-d", "-b", buf, "-t", name)
	defer pasteCancel()
	if out, err := paste.CombinedOutput(); err != nil {
		return c.commandError("paste-buffer", err, pasteCtx, string(out))
	}
	return c.SendKey(name, "Enter")
}

func (c *Client) SendKey(name, key string) error {
	k, ok := normalizeKey(key)
	if !ok {
		return fmt.Errorf("unsupported key %q", key)
	}
	cmd, ctx, cancel := c.command("send-keys", "-t", name, k)
	defer cancel()
	out, err := cmd.CombinedOutput()
	if err != nil {
		return c.commandError("send-keys", err, ctx, string(out))
	}
	return nil
}

func (c *Client) PaneInfo(name string) (dead bool, code int, err error) {
	cmd, ctx, cancel := c.command("list-panes", "-t", name, "-F", "#{pane_dead}\t#{pane_dead_status}")
	defer cancel()
	out, err := cmd.Output()
	if err != nil {
		return false, 0, c.commandError("list-panes", err, ctx, "")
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
	cmd, _, cancel := c.command("resize-window", "-t", name, "-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
	defer cancel()
	_ = cmd.Run()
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
