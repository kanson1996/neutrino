package hub

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestDefaultReportTemplateLanguage(t *testing.T) {
	en := defaultReportTemplate(i18n.EN)
	for _, want := range []string{"# Daily Work Report · {{date}}", "## Overview", "## By project"} {
		if !strings.Contains(en, want) {
			t.Fatalf("English template missing %q:\n%s", want, en)
		}
	}
	zh := defaultReportTemplate(i18n.ZH)
	for _, want := range []string{"# 工作日报 · {{date}}", "## 今日概览", "## 按项目"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("Chinese template missing %q:\n%s", want, zh)
		}
	}
}

func TestFormatReportLanguage(t *testing.T) {
	digests := []protocol.DigestResult{{
		NodeName: "cloud-01",
		Sessions: []protocol.SessionDigest{{
			Title: "fix export", Cwd: "/work/demo",
			UserPrompts: []string{"add auth"}, Summaries: []string{"done"},
			Files: []string{"export.go"}, Commands: []string{"go test ./..."},
			Errors: []string{"one test failed"},
		}},
	}}
	warnings := []string{"cloud-02 offline"}

	en := formatReport("2026-12-05", digests, warnings, i18n.EN)
	for _, want := range []string{
		"# Daily Work Report · 2026-12-05", "- Directory: `/work/demo`",
		"- Requests: add auth", "- Progress: done", "- Files changed: export.go",
		"- Key commands: go test ./...", "- Errors: one test failed",
		"## Collection notes", "- cloud-02 offline",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("English report missing %q:\n%s", want, en)
		}
	}

	zh := formatReport("2026-12-05", digests, warnings, i18n.ZH)
	for _, want := range []string{"# 工作日报 · 2026-12-05", "- 目录：`/work/demo`", "- 需求：add auth", "## 采集提示"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("Chinese report missing %q:\n%s", want, zh)
		}
	}
}

func TestBuildReportPromptLanguage(t *testing.T) {
	en := buildReportPrompt("2026-12-05", "", "focus on risk", "raw facts", i18n.EN)
	for _, want := range []string{
		"daily work report in English", "Use only facts from the raw notes",
		"Date: 2026-12-05", "Extra requirements (take precedence):", "focus on risk",
		"Raw notes:", "raw facts",
	} {
		if !strings.Contains(en, want) {
			t.Fatalf("English prompt missing %q:\n%s", want, en)
		}
	}
	zh := buildReportPrompt("2026-12-05", "", "突出风险", "原始事实", i18n.ZH)
	for _, want := range []string{"中文工作日报", "只使用", "日期：2026-12-05", "额外要求（优先满足）", "突出风险", "原始记录：", "原始事实"} {
		if !strings.Contains(zh, want) {
			t.Fatalf("Chinese prompt missing %q:\n%s", want, zh)
		}
	}
}

func TestReportSettingsDefaultTemplateLanguage(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)

	get := func(query string) string {
		t.Helper()
		resp, err := client.Get(ts.URL + "/api/reports/settings" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var settings struct {
			Template string `json:"template"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&settings); err != nil {
			t.Fatal(err)
		}
		return settings.Template
	}
	if got := get("?lang=en"); !strings.Contains(got, "# Daily Work Report") {
		t.Fatalf("en default template = %q", got)
	}
	if got := get("?lang=zh"); !strings.Contains(got, "# 工作日报") {
		t.Fatalf("zh default template = %q", got)
	}
	if got := get("?lang=en"); strings.Contains(got, "工作日报") {
		t.Fatalf("unexpected Chinese in English default template: %q", got)
	}
}

func TestGenerateReportFactsDraftLanguage(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)

	generate := func(lang string) string {
		t.Helper()
		body := `{"date":"2026-12-05","lang":"` + lang + `"}`
		resp, err := client.Post(ts.URL+"/api/reports/generate", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("generate status = %d", resp.StatusCode)
		}
		var rep struct {
			Markdown string `json:"markdown"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
			t.Fatal(err)
		}
		return rep.Markdown
	}
	en := generate(i18n.EN)
	if !strings.Contains(en, "# Daily Work Report · 2026-12-05") || !strings.Contains(en, "No sessions were collected today.") {
		t.Fatalf("English draft = %q", en)
	}
	zh := generate(i18n.ZH)
	if !strings.Contains(zh, "# 工作日报 · 2026-12-05") || !strings.Contains(zh, "今天没有采集到会话记录") {
		t.Fatalf("Chinese draft = %q", zh)
	}
}
