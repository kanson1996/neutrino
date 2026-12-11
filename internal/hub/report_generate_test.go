package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/protocol"
)

// fakeNode connects a stub node that answers digest and report RPCs. It returns
// the node id and a getter for the last report prompt.
func fakeNode(t *testing.T, ts *httptest.Server, client *http.Client, version string) (string, func() string) {
	t.Helper()
	if version == "" {
		version = "test"
	}
	t.Helper()
	resp, err := client.Post(ts.URL+"/api/enroll-codes", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	var code struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&code); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	body, _ := json.Marshal(protocol.EnrollRequest{
		Code: code.Code, Name: "report-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: version,
	})
	resp, err = http.Post(ts.URL+"/api/enroll", "application/json", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	var er protocol.EnrollResponse
	if err := json.NewDecoder(resp.Body).Decode(&er); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node"
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + er.Token}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.Close(websocket.StatusNormalClosure, "done") })

	var writeMu sync.Mutex
	var promptMu sync.Mutex
	lastPrompt := ""
	send := func(env protocol.Envelope) {
		b, _ := json.Marshal(env)
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = ws.Write(ctx, websocket.MessageText, b)
	}
	hello, _ := json.Marshal(protocol.NodeHello{
		NodeID: er.NodeID, Name: "report-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: version,
	})
	send(protocol.Envelope{Type: "hello", Data: hello})
	go func() {
		for {
			_, data, err := ws.Read(ctx)
			if err != nil {
				return
			}
			var env protocol.Envelope
			if json.Unmarshal(data, &env) != nil || env.Type != "request" {
				continue
			}
			var result any
			switch env.Method {
			case protocol.MethodDigest:
				result = protocol.DigestResult{
					NodeID: er.NodeID, NodeName: "report-node",
					Sessions: []protocol.SessionDigest{{
						SessionID: "s1", Title: "修复导出权限", Cwd: "/work/demo",
						UserPrompts: []string{"修复导出权限"}, Summaries: []string{"已修复并补了测试"},
						Files: []string{"/work/demo/export.go"},
					}},
				}
			case protocol.MethodReport:
				var p protocol.ReportParams
				_ = json.Unmarshal(env.Params, &p)
				promptMu.Lock()
				lastPrompt = p.Prompt
				promptMu.Unlock()
				result = protocol.ReportResult{Markdown: "# 工作日报\n\n- 完成修复导出权限", NodeID: er.NodeID, NodeName: "report-node", Model: p.Model}
			case protocol.MethodUpgrade:
				var p protocol.UpgradeParams
				_ = json.Unmarshal(env.Params, &p)
				result = protocol.UpgradeResult{Version: p.Version}
			default:
				result = map[string]any{}
			}
			raw, _ := json.Marshal(result)
			send(protocol.Envelope{Type: "response", ID: env.ID, Result: raw})
		}
	}()
	time.Sleep(150 * time.Millisecond)
	return er.NodeID, func() string {
		promptMu.Lock()
		defer promptMu.Unlock()
		return lastPrompt
	}
}

func TestGenerateReportWithNode(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	nodeID, lastPrompt := fakeNode(t, ts, client, "test")

	body := `{"date":"2026-12-05","node":"` + nodeID + `","lang":"zh","template":"# 工作日报 · {{date}}\n\n## 今日概览\n- ","prompt":"突出风险"}`
	resp, err := client.Post(ts.URL+"/api/reports/generate", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("generate status %d", resp.StatusCode)
	}
	var queued struct {
		JobID string `json:"job_id"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&queued); err != nil {
		t.Fatal(err)
	}
	if queued.JobID == "" {
		t.Fatal("no job id returned")
	}
	type reportPayload struct {
		Date        string `json:"date"`
		Markdown    string `json:"markdown"`
		GeneratedBy string `json:"generated_by"`
	}
	var rep reportPayload
	deadline := time.Now().Add(5 * time.Second)
	for {
		jr, err := client.Get(ts.URL + "/api/reports/jobs/" + queued.JobID)
		if err != nil {
			t.Fatal(err)
		}
		var job struct {
			Status string         `json:"status"`
			Error  string         `json:"error"`
			Report *reportPayload `json:"report"`
		}
		err = json.NewDecoder(jr.Body).Decode(&job)
		jr.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if job.Status == "error" {
			t.Fatalf("job failed: %s", job.Error)
		}
		if job.Status == "done" {
			if job.Report == nil {
				t.Fatal("job done without report")
			}
			rep = *job.Report
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("report job did not finish")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if rep.Markdown == "" || rep.GeneratedBy != "report-node" {
		t.Fatalf("bad report: %+v", rep)
	}

	prompt := lastPrompt()
	for _, want := range []string{"2026-12-05", "## 今日概览", "突出风险", "修复导出权限", "只使用「原始记录」"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}

	// Settings are remembered for next time.
	resp2, err := client.Get(ts.URL + "/api/reports/settings")
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	var settings struct {
		NodeID   string `json:"node_id"`
		Template string `json:"template"`
		Prompt   string `json:"prompt"`
	}
	if err := json.NewDecoder(resp2.Body).Decode(&settings); err != nil {
		t.Fatal(err)
	}
	if settings.NodeID != nodeID || settings.Prompt != "突出风险" || !strings.Contains(settings.Template, "今日概览") {
		t.Fatalf("settings not saved: %+v", settings)
	}
}

func TestGenerateFactsOnlyReport(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	fakeNode(t, ts, client, "test")

	resp, err := client.Post(ts.URL+"/api/reports/generate", "application/json", strings.NewReader(`{"date":"2026-12-05","node":""}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generate status %d", resp.StatusCode)
	}
	var rep struct {
		Markdown string `json:"markdown"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rep.Markdown, "修复导出权限") {
		t.Fatalf("facts missing from draft:\n%s", rep.Markdown)
	}
}

func TestGenerateReportOfflineNode(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	resp, err := client.Post(ts.URL+"/api/reports/generate", "application/json", strings.NewReader(`{"date":"2026-12-05","node":"missing"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown node, got %d", resp.StatusCode)
	}
}
