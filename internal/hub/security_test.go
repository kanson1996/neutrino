package hub

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
)

func TestSameOrigin(t *testing.T) {
	s := &Server{publicURL: "https://hub.example.com"}
	cases := []struct {
		name   string
		host   string
		origin string
		want   bool
	}{
		{"no origin", "hub.example.com", "", true},
		{"same host", "hub.example.com", "https://hub.example.com", true},
		{"same host with port", "127.0.0.1:8787", "http://127.0.0.1:8787", true},
		{"public url host", "127.0.0.1:8787", "https://hub.example.com", true},
		{"different port", "hub.example.com", "https://hub.example.com:8443", false},
		{"localhost blanket removed", "hub.example.com", "http://localhost:9999", false},
		{"loopback origin", "hub.example.com", "http://127.0.0.1:9999", false},
		{"lookalike suffix", "hub.example.com", "https://hub.example.com.evil.test", false},
		{"null origin", "hub.example.com", "null", false},
		{"non-http scheme", "hub.example.com", "ftp://hub.example.com", false},
		{"userinfo", "hub.example.com", "https://user@hub.example.com", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
			r.Host = tc.host
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if got := s.sameOrigin(r); got != tc.want {
				t.Fatalf("sameOrigin(host=%q, origin=%q) = %v, want %v", tc.host, tc.origin, got, tc.want)
			}
		})
	}
}

func TestSanitizeHost(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{"hub.example.com", "hub.example.com", true},
		{"Hub.Example.COM:8787", "hub.example.com:8787", true},
		{"hub.example.com.", "hub.example.com", true},
		{"127.0.0.1:8787", "127.0.0.1:8787", true},
		{"[::1]:8787", "[::1]:8787", true},
		{"[::1]", "[::1]", true},
		{"::1", "", false},
		{"bad_host", "", false},
		{"-bad.example.com", "", false},
		{"host:0", "", false},
		{"host:99999", "", false},
		{"host:abc", "", false},
		{"evil';touch /tmp/pwn", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := sanitizeHost(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Fatalf("sanitizeHost(%q) = %q, %v; want %q, %v", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}

func TestBaseURL(t *testing.T) {
	s := &Server{
		publicURL: "https://hub.example.com",
		cfg:       &config.HubConfig{Listen: "127.0.0.1:8787"},
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Host = "10.0.0.5:8787"
	if got := s.baseURL(r); got != "https://hub.example.com" {
		t.Fatalf("public_url not preferred: %q", got)
	}

	s.publicURL = ""
	r.Host = "hub.example.com:8787"
	if got := s.baseURL(r); got != "http://hub.example.com:8787" {
		t.Fatalf("valid Host not used: %q", got)
	}
	r.Host = "evil'; touch /tmp/pwn"
	got := s.baseURL(r)
	if strings.Contains(got, "evil") || strings.Contains(got, "'") {
		t.Fatalf("malformed Host was echoed into baseURL: %q", got)
	}
	if got != "http://127.0.0.1:8787" {
		t.Fatalf("unexpected fallback: %q", got)
	}
}

func TestNewHubHTTPServerTimeouts(t *testing.T) {
	srv := newHubHTTPServer("127.0.0.1:0", http.NewServeMux(), nil)
	if srv.ReadTimeout != 30*time.Second || srv.ReadHeaderTimeout != 10*time.Second ||
		srv.IdleTimeout != 120*time.Second || srv.MaxHeaderBytes != 1<<20 {
		t.Fatalf("unexpected server limits: %+v", srv)
	}
	if srv.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout = %v; long update/WebSocket handlers need it disabled", srv.WriteTimeout)
	}
}

func TestLogoutCookieMatchesLoginAttributes(t *testing.T) {
	s := &Server{publicURL: "https://hub.example.com"}
	r := httptest.NewRequest(http.MethodPost, "/api/logout", nil)
	w := httptest.NewRecorder()
	s.handleLogout(w, r)
	resp := w.Result()
	cookies := resp.Cookies()
	if len(cookies) != 1 {
		t.Fatalf("got %d cookies, want 1", len(cookies))
	}
	c := cookies[0]
	if c.Name != sessionCookie || c.Path != "/" || !c.HttpOnly || !c.Secure ||
		c.SameSite != http.SameSiteLaxMode || c.MaxAge >= 0 {
		t.Fatalf("logout cookie attributes mismatch: %+v", c)
	}
}

func TestRotatedCookieSecretInvalidatesOldSession(t *testing.T) {
	oldCfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	}
	_, oldTS, oldClient := testServerWith(t, oldCfg)
	login(t, oldTS, oldClient)
	u, _ := http.NewRequest(http.MethodGet, oldTS.URL+"/api/me", nil)
	resp, err := oldClient.Do(u)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("old session not valid to begin with: %d", resp.StatusCode)
	}
	var oldCookie *http.Cookie
	for _, c := range oldClient.Jar.Cookies(mustParseURL(t, oldTS.URL)) {
		if c.Name == sessionCookie {
			oldCookie = c
		}
	}
	if oldCookie == nil {
		t.Fatal("login did not set a session cookie")
	}

	newCfg := &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	}
	_, newTS, newClient := testServerWith(t, newCfg)
	req, _ := http.NewRequest(http.MethodGet, newTS.URL+"/api/me", nil)
	req.AddCookie(oldCookie)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old cookie after rotation = %d, want 401", resp.StatusCode)
	}
	login(t, newTS, newClient)
	resp, err = newClient.Get(newTS.URL + "/api/me")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("new login after rotation = %d, want 200", resp.StatusCode)
	}
}

func TestPushEndpointValidation(t *testing.T) {
	rejected := []string{
		"http://push.example.com/x",
		"https://127.0.0.1/x",
		"https://10.0.0.1/x",
		"https://169.254.169.254/latest/meta-data",
		"https://[::1]/x",
		"https://localhost/x",
		"https://push.internal/x",
		"",
	}
	for _, endpoint := range rejected {
		if err := validatePushEndpoint(endpoint); err == nil {
			t.Fatalf("endpoint %q was accepted", endpoint)
		}
	}
	for _, endpoint := range []string{
		"https://push.example.com/subscription",
		"https://fcm.googleapis.com/fcm/send/abc",
		"https://203.0.113.10/push", // TEST-NET, public space
	} {
		if err := validatePushEndpoint(endpoint); err != nil {
			t.Fatalf("endpoint %q rejected: %v", endpoint, err)
		}
	}
}

func TestPushSubscribeRejectsInternalEndpoint(t *testing.T) {
	s, _, _ := testServerWith(t, &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
	})
	post := func(endpoint string) int {
		body, _ := json.Marshal(map[string]any{
			"endpoint": endpoint,
			"keys":     map[string]string{"p256dh": "key", "auth": "auth"},
		})
		req := httptest.NewRequest(http.MethodPost, "/api/push/subscribe", bytes.NewReader(body))
		rec := httptest.NewRecorder()
		s.handlePushSubscribe(rec, req)
		return rec.Code
	}
	if code := post("https://169.254.169.254/latest/meta-data"); code != http.StatusBadRequest {
		t.Fatalf("metadata endpoint status = %d, want 400", code)
	}
	if code := post("https://push.example.com/sub"); code != http.StatusOK {
		t.Fatalf("public endpoint status = %d, want 200", code)
	}
}

func TestEnrollRateLimit(t *testing.T) {
	s, ts, _ := testServerWith(t, &config.HubConfig{
		Listen: "127.0.0.1:0", DataDir: t.TempDir(),
		AdminHash: cheapPasswordHash(t, "test-password"), CookieSecret: auth.RandomToken(32),
		TrustedProxies: []string{"127.0.0.1/32"},
	})
	var logs bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(oldWriter)

	post := func(ip, code string) int {
		body, _ := json.Marshal(protocol.EnrollRequest{Code: code})
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/enroll", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-For", ip)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}

	for i := 0; i < enrollMaxFailures; i++ {
		if code := post("203.0.113.7", "WRONG234"); code != http.StatusUnauthorized {
			t.Fatalf("failure %d status = %d, want 401", i+1, code)
		}
	}
	if code := post("203.0.113.7", "WRONG234"); code != http.StatusTooManyRequests {
		t.Fatalf("attempt after limit = %d, want 429", code)
	}
	if strings.Contains(logs.String(), "WRONG234") {
		t.Fatalf("enrollment log leaked the attempted code: %s", logs.String())
	}

	good := "ABCD2345"
	if err := s.st.SaveEnrollCode(auth.HashToken(good), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if code := post("203.0.113.8", good); code != http.StatusOK {
		t.Fatalf("valid code from a different IP = %d, want 200", code)
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
