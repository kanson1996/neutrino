package hub

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

// defaultReportTemplate returns the built-in template for a language. It is
// used until the user saves their own template.
func defaultReportTemplate(lang string) string {
	if i18n.Normalize(lang) == i18n.ZH {
		return reportTemplateZH
	}
	return reportTemplateEN
}

const reportTemplateEN = `# Daily Work Report · {{date}}

## Overview
-

## By project
### Project name
- Completed:
- Key changes:
- Issues:

## Risks and blockers
-

## Tomorrow's plan
-
`

const reportTemplateZH = `# 工作日报 · {{date}}

## 今日概览
-

## 按项目
### 项目名
- 完成：
- 关键改动：
- 问题：

## 风险与阻塞
-

## 明天计划
-
`

const (
	factsTimeout    = 20 * time.Second
	generateTimeout = 4 * time.Minute
	maxFactsChars   = 60000
)

func (s *Server) handleGenerateReport(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Date     string `json:"date"`
		Node     string `json:"node"`
		Template string `json:"template"`
		Prompt   string `json:"prompt"`
		Model    string `json:"model"`
		Lang     string `json:"lang"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	if explicit := i18n.Normalize(body.Lang); explicit != "" {
		lang = explicit
	}
	date := strings.TrimSpace(body.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.ParseInLocation("2006-01-02", date, time.Local); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.date_invalid"))
		return
	}
	nodeID := strings.TrimSpace(body.Node)
	settings := store.ReportSettings{
		Template: strings.TrimSpace(body.Template), Prompt: body.Prompt,
		NodeID: nodeID, Model: strings.TrimSpace(body.Model),
	}
	if settings.Template == "" {
		settings.Template = defaultReportTemplate(lang)
	}
	if err := s.st.SaveReportSettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if nodeID == "" {
		ctx, cancel := context.WithTimeout(r.Context(), factsTimeout)
		defer cancel()
		digests, warnings := s.collectDigests(ctx, date, lang)
		rep := store.Report{Date: date, CreatedAt: protocol.NowMillis(), Markdown: formatReport(date, digests, warnings, lang)}
		if err := s.st.SaveReport(rep); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, rep)
		return
	}

	rec, err := s.st.GetNode(nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, i18n.T(lang, "hub.err.unknown_node"))
		return
	}
	if !s.reg.Online(nodeID) {
		writeError(w, http.StatusBadGateway, i18n.T(lang, "report.node_offline_run", rec.Name))
		return
	}
	// Claude needs 30-90s. Run it as a background job so slow proxies, screen
	// locks or a page reload cannot kill the request.
	job := s.jobs.add()
	go s.runReportJob(job, *rec, date, settings, lang)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "status": jobStatusRunning})
}

func (s *Server) runReportJob(job *reportJob, rec store.NodeRecord, date string, settings store.ReportSettings, lang string) {
	ctx, cancel := context.WithTimeout(context.Background(), generateTimeout)
	defer cancel()
	digests, warnings := s.collectDigests(ctx, date, lang)
	facts := formatReport(date, digests, warnings, lang)
	prompt := buildReportPrompt(date, settings.Template, settings.Prompt, facts, lang)
	var res protocol.ReportResult
	err := s.reg.Call(ctx, rec.ID, protocol.MethodReport, "", protocol.ReportParams{
		Prompt: prompt, Model: settings.Model,
		TimeoutSec: int(generateTimeout / time.Second),
	}, &res)
	if err == nil {
		md := strings.TrimSpace(res.Markdown)
		if md == "" {
			err = fmt.Errorf("%s", i18n.T(lang, "report.claude_empty", rec.Name))
		} else {
			rep := store.Report{
				Date: date, Markdown: md, CreatedAt: protocol.NowMillis(),
				GeneratedBy: nonEmpty(res.NodeName, rec.Name), Model: res.Model,
			}
			if err = s.st.SaveReport(rep); err == nil {
				s.jobs.finish(job, &rep, nil)
				return
			}
		}
	} else {
		err = fmt.Errorf("%s", i18n.T(lang, "report.generate_failed", rec.Name, nodeError(lang, err)))
	}
	s.jobs.finish(job, nil, err)
}

func (s *Server) handleReportJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, i18n.T(s.requestLang(r), "hub.err.report_job_not_found"))
		return
	}
	resp := map[string]any{"id": job.ID, "status": job.Status}
	if job.Report != nil {
		resp["report"] = job.Report
	}
	if job.Error != "" {
		resp["error"] = job.Error
	}
	writeJSON(w, http.StatusOK, resp)
}

// digestParamsForDate converts a hub-local date into explicit day boundaries.
// The node may run in a different timezone; sending milliseconds makes both
// sides agree on exactly which 24 hours the report covers.
func digestParamsForDate(date string) (protocol.DigestParams, error) {
	start, err := time.ParseInLocation("2006-01-02", date, time.Local)
	if err != nil {
		return protocol.DigestParams{}, err
	}
	// AddDate is DST-safe; 24h arithmetic can land on 23:00 or 01:00.
	end := start.AddDate(0, 0, 1).Add(-time.Millisecond)
	fromMS, toMS := start.UnixMilli(), end.UnixMilli()
	return protocol.DigestParams{From: date, To: date, FromMS: &fromMS, ToMS: &toMS}, nil
}

// collectDigests asks every node for the facts of one day. Offline nodes are
// reported as warnings instead of failing the whole report.
func (s *Server) collectDigests(ctx context.Context, date, lang string) ([]protocol.DigestResult, []string) {
	params, err := digestParamsForDate(date)
	if err != nil {
		return nil, []string{i18n.T(lang, "report.invalid_date", err)}
	}
	records, err := s.st.ListNodes()
	if err != nil {
		return nil, []string{i18n.T(lang, "report.list_nodes_failed", err)}
	}
	type result struct {
		digest protocol.DigestResult
		err    error
		node   store.NodeRecord
	}
	results := make([]result, len(records))
	var wg sync.WaitGroup
	for i := range records {
		wg.Add(1)
		go func(idx int, rec store.NodeRecord) {
			defer wg.Done()
			results[idx].node = rec
			if !s.reg.Online(rec.ID) {
				results[idx].err = fmt.Errorf("%s", i18n.T(lang, "report.offline", rec.Name))
				return
			}
			var d protocol.DigestResult
			err := s.reg.Call(ctx, rec.ID, protocol.MethodDigest, "", params, &d)
			results[idx].digest, results[idx].err = d, err
		}(i, records[i])
	}
	wg.Wait()
	digests := make([]protocol.DigestResult, 0, len(records))
	var warnings []string
	for _, res := range results {
		if res.err != nil {
			warnings = append(warnings, res.node.Name+": "+res.err.Error())
			continue
		}
		if res.digest.NodeID == "" {
			res.digest.NodeID = res.node.ID
		}
		if res.digest.NodeName == "" {
			res.digest.NodeName = res.node.Name
		}
		digests = append(digests, res.digest)
	}
	return digests, warnings
}

func (s *Server) handleGetReportSettings(w http.ResponseWriter, r *http.Request) {
	lang := i18n.Normalize(r.URL.Query().Get("lang"))
	if lang == "" {
		lang = s.requestLang(r)
	}
	settings, err := s.st.GetReportSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(settings.Template) == "" {
		settings.Template = defaultReportTemplate(lang)
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleSaveReportSettings(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body store.ReportSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	if strings.TrimSpace(body.Template) == "" {
		body.Template = defaultReportTemplate(lang)
	}
	body.UpdatedAt = protocol.NowMillis()
	if err := s.st.SaveReportSettings(body); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleListReports(w http.ResponseWriter, r *http.Request) {
	reports, err := s.st.ListReports(30)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": reports})
}

func (s *Server) handleGetReport(w http.ResponseWriter, r *http.Request) {
	rep, err := s.st.GetReport(r.PathValue("date"))
	if err != nil {
		writeError(w, http.StatusNotFound, i18n.T(s.requestLang(r), "hub.err.report_not_found"))
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleSaveReport(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	date := r.PathValue("date")
	if _, err := time.ParseInLocation("2006-01-02", date, time.Local); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.date_invalid"))
		return
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	existing, _ := s.st.GetReport(date)
	rep := store.Report{Date: date, Markdown: body.Markdown, CreatedAt: protocol.NowMillis()}
	if existing != nil {
		rep.GeneratedBy = existing.GeneratedBy
		rep.Model = existing.Model
	}
	if err := s.st.SaveReport(rep); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// buildReportPrompt wraps the user's template and extra instructions around the
// collected facts. All prompt wording lives here so nodes stay generic, and the
// report (prompt plus facts draft) follows the requested language.
func buildReportPrompt(date, template, extra, facts, lang string) string {
	if strings.TrimSpace(template) == "" {
		template = defaultReportTemplate(lang)
	}
	template = strings.ReplaceAll(template, "{{date}}", date)
	var b strings.Builder
	b.WriteString(i18n.T(lang, "report.prompt.intro"))
	b.WriteString(i18n.T(lang, "report.prompt.requirements"))
	b.WriteString(i18n.T(lang, "report.prompt.rule_facts"))
	b.WriteString(i18n.T(lang, "report.prompt.rule_omit"))
	b.WriteString(i18n.T(lang, "report.prompt.rule_markdown"))
	b.WriteString(i18n.T(lang, "report.prompt.date", date))
	b.WriteString(i18n.T(lang, "report.prompt.template"))
	b.WriteString(strings.TrimSpace(template))
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString(i18n.T(lang, "report.prompt.extra"))
		b.WriteString(extra)
	}
	b.WriteString(i18n.T(lang, "report.prompt.raw"))
	b.WriteString(limitText(facts, maxFactsChars, lang))
	return b.String()
}

func limitText(s string, n int, lang string) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + i18n.T(lang, "report.truncated")
}

func formatReport(date string, digests []protocol.DigestResult, warnings []string, lang string) string {
	var b strings.Builder
	b.WriteString(i18n.T(lang, "report.title", date))
	if len(digests) == 0 {
		b.WriteString(i18n.T(lang, "report.empty"))
	}
	sort.Slice(digests, func(i, j int) bool { return digests[i].NodeName < digests[j].NodeName })
	for _, d := range digests {
		if len(d.Sessions) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n", nonEmpty(d.NodeName, i18n.T(lang, "report.fallback_node")))
		for _, sess := range d.Sessions {
			fmt.Fprintf(&b, "### %s\n\n", nonEmpty(sess.Title, i18n.T(lang, "report.fallback_session")))
			if sess.Cwd != "" {
				b.WriteString(i18n.T(lang, "report.cwd", sess.Cwd))
			}
			if len(sess.UserPrompts) > 0 {
				b.WriteString(i18n.T(lang, "report.prompts", strings.Join(sess.UserPrompts, i18n.T(lang, "report.join.prompts"))))
			}
			if len(sess.Summaries) > 0 {
				b.WriteString(i18n.T(lang, "report.summaries", strings.Join(sess.Summaries, " ")))
			}
			if len(sess.Files) > 0 {
				b.WriteString(i18n.T(lang, "report.files", strings.Join(sess.Files, i18n.T(lang, "report.join.files"))))
			}
			if len(sess.Commands) > 0 {
				b.WriteString(i18n.T(lang, "report.commands", strings.Join(sess.Commands, i18n.T(lang, "report.join.commands"))))
			}
			if len(sess.GitLog) > 0 {
				b.WriteString(i18n.T(lang, "report.gitlog", strings.Join(sess.GitLog, i18n.T(lang, "report.join.gitlog"))))
			}
			if sess.GitDiffstat != "" {
				b.WriteString(i18n.T(lang, "report.diffstat", sess.GitDiffstat))
			}
			if len(sess.Errors) > 0 {
				b.WriteString(i18n.T(lang, "report.errors", strings.Join(sess.Errors, i18n.T(lang, "report.join.errors"))))
			}
			b.WriteString("\n")
		}
	}
	if len(warnings) > 0 {
		b.WriteString(i18n.T(lang, "report.warnings_header"))
		for _, w := range warnings {
			fmt.Fprintf(&b, "- %s\n", w)
		}
	}
	return b.String()
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
