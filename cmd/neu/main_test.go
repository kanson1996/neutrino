package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/hub"
)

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
