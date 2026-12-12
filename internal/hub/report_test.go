package hub

import (
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestFormatReport(t *testing.T) {
	md := formatReport("2026-12-05", []protocol.DigestResult{
		{
			NodeName: "cloud-01",
			Sessions: []protocol.SessionDigest{{
				Title: "修复导出", Cwd: "/work/demo",
				UserPrompts: []string{"加权限校验"}, Summaries: []string{"已完成"},
				Files: []string{"export.go"}, Commands: []string{"go test ./..."},
				Errors: []string{"一个测试失败"},
			}},
		},
	}, []string{"cloud-02 离线"}, "zh")
	for _, want := range []string{"# 工作日报 · 2026-12-05", "## cloud-01", "修复导出", "export.go", "go test", "cloud-02 离线"} {
		if !strings.Contains(md, want) {
			t.Fatalf("report missing %q:\n%s", want, md)
		}
	}
}
