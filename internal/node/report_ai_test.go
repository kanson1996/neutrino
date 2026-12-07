package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func reportManager(t *testing.T) (*Manager, string, string) {
	t.Helper()
	base := t.TempDir()
	script := filepath.Join(base, "fake-claude")
	body := `#!/bin/sh
printf '%s\n' "$@" > "$ARGS_FILE"
cat > "$PROMPT_FILE"
printf '%s\n' '# 工作日报'
printf '%s\n' ''
printf '%s\n' '- 完成 A'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	argsFile := filepath.Join(base, "args.txt")
	promptFile := filepath.Join(base, "prompt.txt")
	t.Setenv("ARGS_FILE", argsFile)
	t.Setenv("PROMPT_FILE", promptFile)
	m, err := NewManager(&config.NodeConfig{
		NodeID: "n1", Name: "cloud-01", DataDir: filepath.Join(base, "data"),
		ClaudeDir: filepath.Join(base, "claude"), ClaudeBin: script, TmuxBin: "tmux",
	})
	if err != nil {
		t.Fatal(err)
	}
	return m, argsFile, promptFile
}

func TestReportRunsHeadlessClaude(t *testing.T) {
	m, argsFile, promptFile := reportManager(t)
	res, err := m.Report(protocol.ReportParams{Prompt: "请生成日报", Model: "sonnet", TimeoutSec: 30})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Markdown, "# 工作日报") {
		t.Fatalf("bad markdown: %q", res.Markdown)
	}
	if res.NodeID != "n1" || res.NodeName != "cloud-01" || res.Model != "sonnet" {
		t.Fatalf("bad result: %+v", res)
	}
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	argText := string(args)
	for _, want := range []string{"-p", "--no-session-persistence", "--safe-mode", "--output-format", "--tools", "--model"} {
		if !strings.Contains(argText, want) {
			t.Fatalf("missing arg %q in:\n%s", want, argText)
		}
	}
	prompt, err := os.ReadFile(promptFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(prompt)) != "请生成日报" {
		t.Fatalf("prompt not passed on stdin: %q", prompt)
	}
	// Report runs must not create a workspace the session list would pick up.
	if _, err := os.Stat(filepath.Join(m.data, "report-work")); err != nil {
		t.Fatalf("report work dir missing: %v", err)
	}
}

func TestReportFailsWithStderr(t *testing.T) {
	base := t.TempDir()
	script := filepath.Join(base, "fake-claude")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho 'no such model' >&2\nexit 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m, err := NewManager(&config.NodeConfig{
		NodeID: "n1", Name: "cloud-01", DataDir: filepath.Join(base, "data"),
		ClaudeDir: filepath.Join(base, "claude"), ClaudeBin: script, TmuxBin: "tmux",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.Report(protocol.ReportParams{Prompt: "x"})
	if err == nil || !strings.Contains(err.Error(), "no such model") {
		t.Fatalf("expected stderr in error, got %v", err)
	}
}
