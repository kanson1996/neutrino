package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/hub"
	"github.com/kanson1996/neutrino/internal/i18n"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestVersionOutputHasNoChinese(t *testing.T) {
	t.Setenv("NEUTRINO_LANG", "zh")
	if out := versionLine(); hasHan(out) {
		t.Fatalf("version output contains Chinese: %q", out)
	}
}

func TestCLIUsageLanguage(t *testing.T) {
	if out := i18n.T(i18n.EN, "cli.usage"); hasHan(out) {
		t.Fatalf("English usage contains Chinese: %q", out)
	}
	if out := i18n.T(i18n.ZH, "cli.usage"); !hasHan(out) {
		t.Fatalf("Chinese usage has no Chinese text: %q", out)
	}
}

func TestNodeJoinSendsAcceptLanguage(t *testing.T) {
	tests := []struct {
		name string
		env  string
		want string
	}{
		{name: "chinese", env: "zh", want: "zh"},
		{name: "english", env: "en", want: "en"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("NEUTRINO_LANG", tt.env)
			got := make(chan string, 1)
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/enroll" {
					http.NotFound(w, r)
					return
				}
				got <- r.Header.Get("Accept-Language")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"enrollment rejected"}`))
			}))
			defer ts.Close()

			dir := t.TempDir()
			err := nodeJoin([]string{
				"--hub", ts.URL, "--code", "one-time",
				"--config", filepath.Join(dir, "node.json"),
				"--data-dir", filepath.Join(dir, "data"),
			})
			if err == nil || !strings.Contains(err.Error(), "enrollment rejected") {
				t.Fatalf("nodeJoin error = %v, want enrollment rejection", err)
			}
			select {
			case header := <-got:
				if header != tt.want {
					t.Fatalf("enroll Accept-Language = %q, want %q", header, tt.want)
				}
			case <-time.After(time.Second):
				t.Fatal("nodeJoin did not send an enrollment request")
			}
		})
	}
}

func TestHubPasswdRotatesCookieSecret(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hub.json")
	oldHash, err := auth.HashPassword("old-password")
	if err != nil {
		t.Fatal(err)
	}
	oldSecret := auth.RandomToken(32)
	cfg := &config.HubConfig{
		Listen:       "127.0.0.1:0",
		DataDir:      filepath.Join(dir, "data"),
		AdminHash:    oldHash,
		CookieSecret: oldSecret,
	}
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveHub(path, cfg); err != nil {
		t.Fatal(err)
	}

	if err := hubPasswd([]string{"--config", path, "--password", "new-password"}); err != nil {
		t.Fatal(err)
	}
	updated, err := config.LoadHub(path)
	if err != nil {
		t.Fatal(err)
	}
	if updated.CookieSecret == oldSecret || updated.CookieSecret == "" {
		t.Fatal("hub passwd did not rotate cookie_secret")
	}
	if !auth.VerifyPassword(updated.AdminHash, "new-password") {
		t.Fatal("new password was not stored")
	}
	oldCookie := auth.SignSession([]byte(oldSecret), "admin", time.Hour)
	if _, ok := auth.VerifySession([]byte(updated.CookieSecret), oldCookie); ok {
		t.Fatal("cookie signed with the old secret still verifies")
	}

	srv, err := hub.New(updated)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/me", nil)
	req.AddCookie(&http.Cookie{Name: "neu_session", Value: oldCookie})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old cookie after passwd = %d, want 401", resp.StatusCode)
	}

	resp, err = http.Post(ts.URL+"/api/login", "application/json", strings.NewReader(`{"password":"new-password"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login with new password = %d, want 200", resp.StatusCode)
	}
}

func TestResolveBuildInfo(t *testing.T) {
	buildInfo := func(version, revision string) *debug.BuildInfo {
		bi := &debug.BuildInfo{Main: debug.Module{Version: version}}
		if revision != "" {
			bi.Settings = append(bi.Settings, debug.BuildSetting{Key: "vcs.revision", Value: revision})
		}
		return bi
	}
	tests := []struct {
		name       string
		ldVersion  string
		ldCommit   string
		bi         *debug.BuildInfo
		wantVer    string
		wantCommit string
	}{
		{
			name:       "ldflags win over build info",
			ldVersion:  "v1.2.3",
			ldCommit:   "abc1234",
			bi:         buildInfo("v9.9.9", "0123456789abcdef0123456789abcdef01234567"),
			wantVer:    "v1.2.3",
			wantCommit: "abc1234",
		},
		{
			name:       "go install version fills dev",
			ldVersion:  "dev",
			bi:         buildInfo("v0.2.0", ""),
			wantVer:    "v0.2.0",
			wantCommit: "",
		},
		{
			name:       "empty ld version falls back",
			ldVersion:  "",
			bi:         buildInfo("v0.2.0", ""),
			wantVer:    "v0.2.0",
			wantCommit: "",
		},
		{
			name:       "devel is not a release version",
			ldVersion:  "dev",
			bi:         buildInfo("(devel)", ""),
			wantVer:    "dev",
			wantCommit: "",
		},
		{
			name:       "empty build info version keeps dev",
			ldVersion:  "dev",
			bi:         buildInfo("", ""),
			wantVer:    "dev",
			wantCommit: "",
		},
		{
			name:       "vcs revision fills a missing commit",
			ldVersion:  "v1.2.3",
			bi:         buildInfo("v9.9.9", "0123456789abcdef"),
			wantVer:    "v1.2.3",
			wantCommit: "0123456",
		},
		{
			name:       "short vcs revision is kept as is",
			ldVersion:  "v1.2.3",
			bi:         buildInfo("v9.9.9", "abc"),
			wantVer:    "v1.2.3",
			wantCommit: "abc",
		},
		{
			name:       "nil build info keeps defaults",
			ldVersion:  "dev",
			bi:         nil,
			wantVer:    "dev",
			wantCommit: "",
		},
		{
			name:       "empty everything normalizes to dev",
			ldVersion:  "",
			bi:         nil,
			wantVer:    "dev",
			wantCommit: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotVer, gotCommit := resolveBuildInfo(tt.ldVersion, tt.ldCommit, tt.bi)
			if gotVer != tt.wantVer || gotCommit != tt.wantCommit {
				t.Fatalf("resolveBuildInfo(%q, %q) = (%q, %q), want (%q, %q)",
					tt.ldVersion, tt.ldCommit, gotVer, gotCommit, tt.wantVer, tt.wantCommit)
			}
		})
	}
}
