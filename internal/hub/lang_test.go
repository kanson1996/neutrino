package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func putLang(t *testing.T, ts *httptest.Server, client *http.Client, body string) (*http.Response, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPut, ts.URL+"/api/settings/lang", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestSetLangEndpoint(t *testing.T) {
	s, ts, client := testServer(t)

	resp, _ := putLang(t, ts, nil, `{"lang":"zh"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}

	login(t, ts, client)

	req, err := http.NewRequest(http.MethodPut, ts.URL+"/api/settings/lang", strings.NewReader(`{"lang":"fr"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept-Language", "en-US")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var invalid struct {
		Error string `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&invalid)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest || invalid.Error != i18n.T(i18n.EN, "hub.err.lang_invalid") {
		t.Fatalf("invalid lang: status=%d body=%+v", resp.StatusCode, invalid)
	}
	if s.Lang() != i18n.EN {
		t.Fatalf("invalid value changed the server language to %q", s.Lang())
	}

	resp, out := putLang(t, ts, client, `{"lang":"zh"}`)
	if resp.StatusCode != http.StatusOK || out["lang"] != "zh" {
		t.Fatalf("set zh: status=%d body=%+v", resp.StatusCode, out)
	}
	if s.Lang() != i18n.ZH {
		t.Fatalf("server language = %q, want zh", s.Lang())
	}
	if got, err := s.st.GetLang(); err != nil || got != i18n.ZH {
		t.Fatalf("stored language = %q, %v", got, err)
	}
}

func TestNewReadsStoredLang(t *testing.T) {
	cfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	}
	s1, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if s1.Lang() != i18n.EN {
		t.Fatalf("default language = %q, want en", s1.Lang())
	}
	if err := s1.st.SetLang(i18n.ZH); err != nil {
		t.Fatal(err)
	}
	if err := s1.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if s2.Lang() != i18n.ZH {
		t.Fatalf("language after restart = %q, want zh", s2.Lang())
	}
}

func TestRequestLanguagePrecedence(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)

	getError := func(accept string) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+"/api/reports/2026-01-02", nil)
		if err != nil {
			t.Fatal(err)
		}
		if accept != "" {
			req.Header.Set("Accept-Language", accept)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body struct {
			Error string `json:"error"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Error
	}

	if got := getError("zh-CN,zh;q=0.9"); got != i18n.T(i18n.ZH, "hub.err.report_not_found") {
		t.Fatalf("zh header -> %q", got)
	}
	if got := getError("en-US,en;q=0.9"); got != i18n.T(i18n.EN, "hub.err.report_not_found") {
		t.Fatalf("en header -> %q", got)
	}
	if got := getError(""); got != i18n.T(i18n.EN, "hub.err.report_not_found") {
		t.Fatalf("no header, default language -> %q", got)
	}
	if resp, _ := putLang(t, ts, client, `{"lang":"zh"}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("set zh status = %d", resp.StatusCode)
	}
	if got := getError(""); got != i18n.T(i18n.ZH, "hub.err.report_not_found") {
		t.Fatalf("no header, stored zh -> %q", got)
	}
}

func TestNodeUpdateErrorsFollowRequestLanguage(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)

	post := func(accept string) string {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/nodes/missing/update", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept-Language", accept)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", resp.StatusCode)
		}
		var body struct {
			Error string `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&body)
		return body.Error
	}
	if got := post("en-US"); got != i18n.T(i18n.EN, "hub.err.unknown_node") {
		t.Fatalf("en error = %q", got)
	}
	if got := post("zh-CN"); got != i18n.T(i18n.ZH, "hub.err.unknown_node") {
		t.Fatalf("zh error = %q", got)
	}
}

// connectLangNode enrolls a stub node and sends hello, returning the socket and
// its read context.
func connectLangNode(t *testing.T, ts *httptest.Server, client *http.Client) (*websocket.Conn, context.Context) {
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
		Code: code.Code, Name: "lang-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: "v0.1.0",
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
	hello, _ := json.Marshal(protocol.NodeHello{
		NodeID: er.NodeID, Name: "lang-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: "v0.1.0",
	})
	raw, _ := json.Marshal(protocol.Envelope{Type: "hello", Data: hello})
	if err := ws.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatal(err)
	}
	return ws, ctx
}

func readLang(t *testing.T, ctx context.Context, ws *websocket.Conn) string {
	t.Helper()
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("read lang message: %v", err)
		}
		var env protocol.Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		if env.Type == "lang" {
			return env.Lang
		}
	}
}

func TestLangBroadcastToNodes(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	ws, ctx := connectLangNode(t, ts, client)

	if got := readLang(t, ctx, ws); got != i18n.EN {
		t.Fatalf("hello lang = %q, want en", got)
	}
	resp, _ := putLang(t, ts, client, `{"lang":"zh"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("set zh status = %d", resp.StatusCode)
	}
	if got := readLang(t, ctx, ws); got != i18n.ZH {
		t.Fatalf("broadcast lang = %q, want zh", got)
	}
}
