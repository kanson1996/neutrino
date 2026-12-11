package hub

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"golang.org/x/crypto/argon2"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
)

func testServer(t *testing.T) (*Server, *httptest.Server, *http.Client) {
	t.Helper()
	hash, err := auth.HashPassword("test-password")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.HubConfig{
		Listen: "127.0.0.1:0", PublicURL: "", DataDir: t.TempDir(),
		AdminHash: hash, CookieSecret: auth.RandomToken(32),
		VAPIDPublicKey: "pub", VAPIDPrivateKey: "priv",
	}
	return testServerWith(t, cfg)
}

func testServerWith(t *testing.T, cfg *config.HubConfig) (*Server, *httptest.Server, *http.Client) {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		ts.Close()
		_ = s.Close()
	})
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 5 * time.Second}
	return s, ts, client
}

// cheapPasswordHash keeps limiter tests fast. The real parameters are covered
// by auth tests; these tests only need a valid encoded hash.
func cheapPasswordHash(t *testing.T, password string) string {
	t.Helper()
	salt := []byte("0123456789abcdef")
	key := argon2.IDKey([]byte(password), salt, 1, 8, 1, 32)
	return fmt.Sprintf("$argon2id$v=19$m=8,t=1,p=1$%s$%s",
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key))
}

func limiterTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	s, ts, _ := testServerWith(t, &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	})
	return s, ts
}

func postLoginPassword(t *testing.T, ts *httptest.Server, password string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/login",
		strings.NewReader(fmt.Sprintf(`{"password":%q}`, password)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestLoginLimiterCountsOnlyFailures(t *testing.T) {
	s, ts := limiterTestServer(t)
	for i := 0; i < loginMaxFailures; i++ {
		if code := postLoginPassword(t, ts, "wrong-password"); code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, code)
		}
	}
	if code := postLoginPassword(t, ts, "wrong-password"); code != http.StatusTooManyRequests {
		t.Fatalf("attempt after %d failures = %d, want 429", loginMaxFailures, code)
	}
	s.limiter.mu.Lock()
	blocked := len(s.limiter.entries) == 1
	s.limiter.mu.Unlock()
	if !blocked {
		t.Fatal("failure entry was not recorded")
	}
}

func TestLoginSuccessResetsFailures(t *testing.T) {
	s, ts := limiterTestServer(t)
	for i := 0; i < loginMaxFailures-1; i++ {
		if code := postLoginPassword(t, ts, "wrong-password"); code != http.StatusUnauthorized {
			t.Fatalf("pre-login failure %d status = %d", i+1, code)
		}
	}
	if code := postLoginPassword(t, ts, "test-password"); code != http.StatusOK {
		t.Fatalf("successful login status = %d", code)
	}
	s.limiter.mu.Lock()
	remaining := len(s.limiter.entries)
	s.limiter.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("successful login left %d limiter entries", remaining)
	}
	for i := 0; i < loginMaxFailures; i++ {
		if code := postLoginPassword(t, ts, "wrong-password"); code != http.StatusUnauthorized {
			t.Fatalf("post-reset failure %d status = %d, want 401", i+1, code)
		}
	}
}

func TestLoginLimiterPrunesExpiredEntries(t *testing.T) {
	l := newLoginLimiter()
	now := time.Unix(1_000_000, 0)
	l.now = func() time.Time { return now }
	for i := 0; i < loginMaxFailures; i++ {
		if !l.allow("192.0.2.1") {
			t.Fatalf("attempt %d blocked too early", i+1)
		}
		l.fail("192.0.2.1")
	}
	if l.allow("192.0.2.1") {
		t.Fatal("limiter did not block after max failures")
	}
	now = now.Add(loginWindow)
	if !l.allow("192.0.2.1") {
		t.Fatal("expired entry was not pruned")
	}
	l.mu.Lock()
	n := len(l.entries)
	l.mu.Unlock()
	if n != 0 {
		t.Fatalf("expired entries remain: %d", n)
	}

	for i := 0; i < 3; i++ {
		l.fail("192.0.2.2")
	}
	l.succeed("192.0.2.2")
	if !l.allow("192.0.2.2") {
		t.Fatal("success did not clear the failure count")
	}
}

func TestClientIPTrustedProxies(t *testing.T) {
	cfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
		TrustedProxies: []string{"127.0.0.1/32", "10.0.0.0/8"},
	}
	s, _, _ := testServerWith(t, cfg)

	request := func(remote, xff string) string {
		r := httptest.NewRequest(http.MethodPost, "/api/login", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return s.clientIP(r)
	}
	cases := []struct {
		name, remote, xff, want string
	}{
		{"trusted proxy, single hop", "127.0.0.1:4444", "203.0.113.9", "203.0.113.9"},
		{"trusted proxy, multi hop", "127.0.0.1:4444", "198.51.100.7, 10.1.2.3", "198.51.100.7"},
		{"spoofed left value ignored", "127.0.0.1:4444", "1.2.3.4, 203.0.113.9", "203.0.113.9"},
		{"all hops trusted", "127.0.0.1:4444", "10.0.0.9, 10.1.2.3", "10.0.0.9"},
		{"no header", "127.0.0.1:4444", "", "127.0.0.1"},
		{"untrusted peer ignores header", "198.51.100.5:4444", "203.0.113.9", "198.51.100.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := request(tc.remote, tc.xff); got != tc.want {
				t.Fatalf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}

	untrustedCfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	}
	plain, _, _ := testServerWith(t, untrustedCfg)
	r := httptest.NewRequest(http.MethodPost, "/api/login", nil)
	r.RemoteAddr = "127.0.0.1:4444"
	r.Header.Set("X-Forwarded-For", "203.0.113.9")
	if got := plain.clientIP(r); got != "127.0.0.1" {
		t.Fatalf("unconfigured proxy trusted the header: %q", got)
	}
}

func TestInvalidTrustedProxyRejected(t *testing.T) {
	cfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
		TrustedProxies: []string{"not-an-ip"},
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("invalid trusted_proxies entry was accepted")
	}
}

func TestLoginArgon2ConcurrencyCap(t *testing.T) {
	s, ts := limiterTestServer(t)
	for i := 0; i < cap(s.loginSem); i++ {
		s.loginSem <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(s.loginSem); i++ {
			<-s.loginSem
		}
	}()
	if code := postLoginPassword(t, ts, "test-password"); code != http.StatusServiceUnavailable {
		t.Fatalf("login with full verifier semaphore = %d, want 503", code)
	}
}

func login(t *testing.T, ts *httptest.Server, client *http.Client) {
	t.Helper()
	body := strings.NewReader(`{"password":"test-password"}`)
	resp, err := client.Post(ts.URL+"/api/login", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status %d", resp.StatusCode)
	}
}

func TestAuthAndStatic(t *testing.T) {
	_, ts, client := testServer(t)
	resp, err := client.Get(ts.URL + "/api/summary")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}
	login(t, ts, client)
	resp, err = client.Get(ts.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me status = %d", resp.StatusCode)
	}
	for _, p := range []string{"/", "/app.js", "/app.css", "/sw.js", "/manifest.webmanifest"} {
		resp, err := client.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", p, resp.StatusCode)
		}
		if p == "/manifest.webmanifest" && !strings.Contains(resp.Header.Get("Content-Type"), "manifest+json") {
			t.Fatalf("manifest content type = %q", resp.Header.Get("Content-Type"))
		}
		if strings.HasPrefix(p, "/app.") && resp.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s cache-control = %q", p, resp.Header.Get("Cache-Control"))
		}
	}
}

func TestEnrollNodeWebSocketAndNotification(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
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
	if code.Code == "" {
		t.Fatal("empty enrollment code")
	}
	enrollBody, _ := json.Marshal(protocol.EnrollRequest{
		Code: code.Code, Name: "test-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: "test",
	})
	resp, err = http.Post(ts.URL+"/api/enroll", "application/json", strings.NewReader(string(enrollBody)))
	if err != nil {
		t.Fatal(err)
	}
	var er protocol.EnrollResponse
	if err := json.NewDecoder(resp.Body).Decode(&er); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if er.NodeID == "" || er.Token == "" {
		t.Fatalf("bad enroll response: %+v", er)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/ws/node"
	ws, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + er.Token}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close(websocket.StatusNormalClosure, "test done")
	var writeMu sync.Mutex
	send := func(env protocol.Envelope) error {
		b, _ := json.Marshal(env)
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.Write(ctx, websocket.MessageText, b)
	}
	helloData, _ := json.Marshal(protocol.NodeHello{
		NodeID: er.NodeID, Name: "test-node", Hostname: "host", OS: "linux", Arch: "amd64", Version: "test",
	})
	if err := send(protocol.Envelope{Type: "hello", Data: helloData}); err != nil {
		t.Fatal(err)
	}
	// Answer hub RPCs so summary can complete.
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
			resp, _ := json.Marshal(protocol.Envelope{Type: "response", ID: env.ID, Result: json.RawMessage("[]")})
			writeMu.Lock()
			_ = ws.Write(ctx, websocket.MessageText, resp)
			writeMu.Unlock()
		}
	}()
	time.Sleep(100 * time.Millisecond)
	resp, err = client.Get(ts.URL + "/api/nodes")
	if err != nil {
		t.Fatal(err)
	}
	var nodes struct {
		Nodes []protocol.NodeSummary `json:"nodes"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&nodes); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(nodes.Nodes) != 1 || !nodes.Nodes[0].Online {
		t.Fatalf("node not online: %+v", nodes.Nodes)
	}
	note := protocol.Notification{
		ID: "n1", NodeID: er.NodeID, SessionID: "s1", Kind: "permission",
		Title: "需要你的确认", Body: "test", CreatedAt: protocol.NowMillis(),
	}
	noteData, _ := json.Marshal(note)
	if err := send(protocol.Envelope{Type: "event", Event: "notification", Data: noteData}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	resp, err = client.Get(ts.URL + "/api/inbox")
	if err != nil {
		t.Fatal(err)
	}
	var inbox struct {
		Notifications []protocol.Notification `json:"notifications"`
		Unread        int                     `json:"unread"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&inbox); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if inbox.Unread != 1 || len(inbox.Notifications) != 1 {
		t.Fatalf("notification not stored: %+v", inbox)
	}
}

func TestInstallScriptContainsCode(t *testing.T) {
	_, ts, _ := testServer(t)
	resp, err := http.Get(ts.URL + "/install.sh")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var b strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	if !strings.Contains(b.String(), "/download/neu") || !strings.Contains(b.String(), "--code") {
		t.Fatalf("unexpected install script:\n%s", b.String())
	}
}

// otherPlatform returns a GOOS/GOARCH pair different from the running test binary.
func otherPlatform() (string, string) {
	if runtime.GOOS == "darwin" {
		return "linux", "amd64"
	}
	return "darwin", "arm64"
}

func TestDownloadCrossPlatformBinary(t *testing.T) {
	s, ts, _ := testServer(t)
	osName, arch := otherPlatform()
	dist := filepath.Join(s.cfg.DataDir, "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	want := []byte("fake node binary\n")
	if err := os.WriteFile(filepath.Join(dist, "neu-"+osName+"-"+arch), want, 0o755); err != nil {
		t.Fatal(err)
	}
	resp, err := http.Get(ts.URL + "/download/neu?os=" + osName + "&arch=" + arch)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("download status %d", resp.StatusCode)
	}
	got, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("unexpected binary: %q", got)
	}
}

func TestDownloadMissingCrossPlatformBinary(t *testing.T) {
	_, ts, _ := testServer(t)
	osName, arch := otherPlatform()
	resp, err := http.Get(ts.URL + "/download/neu?os=" + osName + "&arch=" + arch)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
}

func TestSaveReport(t *testing.T) {
	_, ts, client := testServer(t)
	login(t, ts, client)
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/reports/2026-12-05", strings.NewReader(`{"markdown":"# 我的日报"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("save status = %d", resp.StatusCode)
	}
	resp, err = client.Get(ts.URL + "/api/reports/2026-12-05")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var rep store.Report
	if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil {
		t.Fatal(err)
	}
	if rep.Markdown != "# 我的日报" {
		t.Fatalf("unexpected markdown: %q", rep.Markdown)
	}
}
