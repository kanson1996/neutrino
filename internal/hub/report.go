package hub

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

// defaultReportTemplate is used until the user saves their own template.
const defaultReportTemplate = `# 工作日报 · {{date}}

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
	var body struct {
		Date     string `json:"date"`
		Node     string `json:"node"`
		Template string `json:"template"`
		Prompt   string `json:"prompt"`
		Model    string `json:"model"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	date := strings.TrimSpace(body.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.ParseInLocation("2006-01-02", date, time.Local); err != nil {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	nodeID := strings.TrimSpace(body.Node)
	settings := store.ReportSettings{
		Template: strings.TrimSpace(body.Template), Prompt: body.Prompt,
		NodeID: nodeID, Model: strings.TrimSpace(body.Model),
	}
	if settings.Template == "" {
		settings.Template = defaultReportTemplate
	}
	if err := s.st.SaveReportSettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if nodeID == "" {
		ctx, cancel := context.WithTimeout(r.Context(), factsTimeout)
		defer cancel()
		digests, warnings := s.collectDigests(ctx, date)
		rep := store.Report{Date: date, CreatedAt: protocol.NowMillis(), Markdown: formatReport(date, digests, warnings)}
		if err := s.st.SaveReport(rep); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, rep)
		return
	}

	rec, err := s.st.GetNode(nodeID)
	if err != nil {
		writeError(w, http.StatusNotFound, "unknown node")
		return
	}
	if !s.reg.Online(nodeID) {
		writeError(w, http.StatusBadGateway, rec.Name+" 离线，无法运行 Claude")
		return
	}
	// Claude needs 30-90s. Run it as a background job so slow proxies, screen
	// locks or a page reload cannot kill the request.
	job := s.jobs.add()
	go s.runReportJob(job, *rec, date, settings)
	writeJSON(w, http.StatusAccepted, map[string]any{"job_id": job.ID, "status": jobStatusRunning})
}

func (s *Server) runReportJob(job *reportJob, rec store.NodeRecord, date string, settings store.ReportSettings) {
	ctx, cancel := context.WithTimeout(context.Background(), generateTimeout)
	defer cancel()
	digests, warnings := s.collectDigests(ctx, date)
	facts := formatReport(date, digests, warnings)
	prompt := buildReportPrompt(date, settings.Template, settings.Prompt, facts)
	var res protocol.ReportResult
	err := s.reg.Call(ctx, rec.ID, protocol.MethodReport, "", protocol.ReportParams{
		Prompt: prompt, Model: settings.Model,
		TimeoutSec: int(generateTimeout / time.Second),
	}, &res)
	if err == nil {
		md := strings.TrimSpace(res.Markdown)
		if md == "" {
			err = fmt.Errorf("%s 上的 Claude 没有返回内容", rec.Name)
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
		err = fmt.Errorf("%s 生成失败：%w", rec.Name, err)
	}
	s.jobs.finish(job, nil, err)
}

func (s *Server) handleReportJob(w http.ResponseWriter, r *http.Request) {
	job, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "report job not found")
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
func (s *Server) collectDigests(ctx context.Context, date string) ([]protocol.DigestResult, []string) {
	params, err := digestParamsForDate(date)
	if err != nil {
		return nil, []string{"日期无效：" + err.Error()}
	}
	records, err := s.st.ListNodes()
	if err != nil {
		return nil, []string{"读取机器列表失败：" + err.Error()}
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
				results[idx].err = fmt.Errorf("%s 离线", rec.Name)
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
	settings, err := s.st.GetReportSettings()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if strings.TrimSpace(settings.Template) == "" {
		settings.Template = defaultReportTemplate
	}
	writeJSON(w, http.StatusOK, settings)
}

func (s *Server) handleSaveReportSettings(w http.ResponseWriter, r *http.Request) {
	var body store.ReportSettings
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if strings.TrimSpace(body.Template) == "" {
		body.Template = defaultReportTemplate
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
		writeError(w, http.StatusNotFound, "report not found")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleSaveReport(w http.ResponseWriter, r *http.Request) {
	date := r.PathValue("date")
	if _, err := time.ParseInLocation("2006-01-02", date, time.Local); err != nil {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	var body struct {
		Markdown string `json:"markdown"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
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
// collected facts. All prompt wording lives here so nodes stay generic.
func buildReportPrompt(date, template, extra, facts string) string {
	if strings.TrimSpace(template) == "" {
		template = defaultReportTemplate
	}
	template = strings.ReplaceAll(template, "{{date}}", date)
	var b strings.Builder
	b.WriteString("你是一名严谨的技术助理，负责把原始工作记录整理成中文工作日报。\n\n")
	b.WriteString("要求：\n")
	b.WriteString("- 只使用「原始记录」中的事实，不要编造项目、数字、文件名或结论；\n")
	b.WriteString("- 没有信息的条目直接省略，不要写“无”或“待补充”；\n")
	b.WriteString("- 直接输出 Markdown 正文，不要输出解释、前言或代码块围栏。\n\n")
	fmt.Fprintf(&b, "日期：%s\n\n", date)
	b.WriteString("请严格按下面的模板组织内容：\n\n")
	b.WriteString(strings.TrimSpace(template))
	if extra = strings.TrimSpace(extra); extra != "" {
		b.WriteString("\n\n额外要求（优先满足）：\n")
		b.WriteString(extra)
	}
	b.WriteString("\n\n原始记录：\n\n")
	b.WriteString(limitText(facts, maxFactsChars))
	return b.String()
}

func limitText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "\n…（原始记录过长，已截断）"
}

func formatReport(date string, digests []protocol.DigestResult, warnings []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# 工作日报 · %s\n\n", date)
	if len(digests) == 0 {
		b.WriteString("今天没有采集到会话记录。\n")
	}
	sort.Slice(digests, func(i, j int) bool { return digests[i].NodeName < digests[j].NodeName })
	for _, d := range digests {
		if len(d.Sessions) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## %s\n\n", nonEmpty(d.NodeName, "节点"))
		for _, sess := range d.Sessions {
			fmt.Fprintf(&b, "### %s\n\n", nonEmpty(sess.Title, "会话"))
			if sess.Cwd != "" {
				fmt.Fprintf(&b, "- 目录：`%s`\n", sess.Cwd)
			}
			if len(sess.UserPrompts) > 0 {
				fmt.Fprintf(&b, "- 需求：%s\n", strings.Join(sess.UserPrompts, "；"))
			}
			if len(sess.Summaries) > 0 {
				fmt.Fprintf(&b, "- 进展：%s\n", strings.Join(sess.Summaries, " "))
			}
			if len(sess.Files) > 0 {
				fmt.Fprintf(&b, "- 改动文件：%s\n", strings.Join(sess.Files, "、"))
			}
			if len(sess.Commands) > 0 {
				fmt.Fprintf(&b, "- 关键命令：%s\n", strings.Join(sess.Commands, "、"))
			}
			if len(sess.GitLog) > 0 {
				fmt.Fprintf(&b, "- 近期提交：%s\n", strings.Join(sess.GitLog, "；"))
			}
			if sess.GitDiffstat != "" {
				fmt.Fprintf(&b, "- 未提交变更：%s\n", sess.GitDiffstat)
			}
			if len(sess.Errors) > 0 {
				fmt.Fprintf(&b, "- 异常：%s\n", strings.Join(sess.Errors, "；"))
			}
			b.WriteString("\n")
		}
	}
	if len(warnings) > 0 {
		b.WriteString("## 采集提示\n\n")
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
