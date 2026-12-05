package hub

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"neutrino/internal/protocol"
	"neutrino/internal/store"
)

func (s *Server) handleGenerateReport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Date string `json:"date"`
	}
	_ = decodeJSON(r, &body)
	date := strings.TrimSpace(body.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	if _, err := time.ParseInLocation("2006-01-02", date, time.Local); err != nil {
		writeError(w, http.StatusBadRequest, "date must be YYYY-MM-DD")
		return
	}
	records, err := s.st.ListNodes()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	type result struct {
		digest protocol.DigestResult
		err    error
		node   store.NodeRecord
	}
	results := make([]result, len(records))
	var wg sync.WaitGroup
	for i := range records {
		rec := records[i]
		wg.Add(1)
		go func(idx int, rec store.NodeRecord) {
			defer wg.Done()
			results[idx].node = rec
			if !s.reg.Online(rec.ID) {
				results[idx].err = fmt.Errorf("%s 离线", rec.Name)
				return
			}
			var d protocol.DigestResult
			err := s.reg.Call(ctx, rec.ID, protocol.MethodDigest, "", protocol.DigestParams{From: date, To: date}, &d)
			results[idx].digest, results[idx].err = d, err
		}(i, rec)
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
	md := formatReport(date, digests, warnings)
	rep := store.Report{Date: date, Markdown: md, CreatedAt: protocol.NowMillis()}
	if err := s.st.SaveReport(rep); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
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
	rep := store.Report{Date: date, Markdown: body.Markdown, CreatedAt: protocol.NowMillis()}
	if err := s.st.SaveReport(rep); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rep)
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
