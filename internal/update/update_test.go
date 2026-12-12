package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"v0.2.0", "v0.1.0", 1},
		{"0.1.0", "v0.1.0", 0},
		{"v0.1.10", "v0.1.9", 1},
		{"v1.0.0", "v0.99.99", 1},
		{"v0.2.0-rc1", "v0.2.0", -1},
		{"v0.2.0", "v0.2.0-rc1", 1},
		{"dev", "v0.1.0", 0},
		{"garbage", "v0.1.0", 0},
	}
	for _, c := range cases {
		got := CompareVersions(c.a, c.b)
		if sign(got) != c.want {
			t.Fatalf("CompareVersions(%q,%q)=%d, want %d", c.a, c.b, got, c.want)
		}
	}
	if !Newer("v0.2.0", "v0.1.0") {
		t.Fatal("expected newer")
	}
	if Newer("v0.1.0", "dev") {
		t.Fatal("dev builds are never auto-upgraded")
	}
	if !IsDev("dev") || IsDev("v0.1.0") {
		t.Fatal("IsDev mismatch")
	}
}

func sign(n int) int {
	switch {
	case n > 0:
		return 1
	case n < 0:
		return -1
	default:
		return 0
	}
}

func TestLatestAndStatus(t *testing.T) {
	var auth string
	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if r.URL.Path != "/repos/kanson1996/neutrino/releases/latest" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name": "v0.3.0", "body": "notes", "html_url": "https://example/rel",
			"published_at": time.Now().Format(time.RFC3339),
			"assets": []map[string]string{
				{"name": "neu-linux-amd64", "url": srvURL + "/bin", "browser_download_url": "https://example/neu-linux-amd64"},
				{"name": "checksums.txt", "url": srvURL + "/checksums.txt", "browser_download_url": "https://example/checksums.txt"},
			},
		})
	}))
	defer srv.Close()
	srvURL = srv.URL

	c := &Client{Repo: "kanson1996/neutrino", APIBase: srv.URL, HTTP: srv.Client(), Token: "t"}
	st, err := c.Check(context.Background(), "v0.2.0", "abc", "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Available || st.Latest != "v0.3.0" || st.Asset != "neu-linux-amd64" || st.Notes != "notes" {
		t.Fatalf("bad status: %+v", st)
	}
	if auth != "Bearer t" {
		t.Fatalf("token not sent: %q", auth)
	}

	// Other platforms have no asset, so the hub must not offer a download.
	st, err = c.Check(context.Background(), "v0.2.0", "abc", "darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if st.Asset != "" {
		t.Fatalf("unexpected asset: %+v", st)
	}
}

func TestDownloadChecksumAndVerifyVersion(t *testing.T) {
	dir := t.TempDir()
	payload := []byte("#!/bin/sh\necho 'neutrino v0.3.0 (linux/amd64)'\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/bin":
			_, _ = w.Write(payload)
		case "/checksums.txt":
			_, _ = w.Write([]byte("0000000000000000000000000000000000000000000000000000000000000000  neu-linux-amd64\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dest := filepath.Join(dir, "neu-linux-amd64")
	if err := Download(context.Background(), srv.Client(), srv.URL+"/bin", dest, ""); err != nil {
		t.Fatal(err)
	}
	if err := VerifyVersion(dest, "v0.3.0"); err != nil {
		t.Fatal(err)
	}
	if err := VerifyVersion(dest, "v9.9.9"); err == nil {
		t.Fatal("version mismatch accepted")
	}
	sums, err := FetchChecksums(context.Background(), srv.Client(), srv.URL+"/checksums.txt", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifyChecksum(dest, sums["neu-linux-amd64"]); err == nil {
		t.Fatal("bad checksum accepted")
	}
	good, _ := fileSHA256(dest)
	if err := VerifyChecksum(dest, good); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyVersionRequiresExactToken(t *testing.T) {
	dir := t.TempDir()
	writeScript := func(name, line string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho '"+line+"'\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	v110 := writeScript("v110", "neutrino v0.1.10 (linux/amd64)")
	if err := VerifyVersion(v110, "v0.1.10"); err != nil {
		t.Fatalf("exact version rejected: %v", err)
	}
	if err := VerifyVersion(v110, "v0.1.1"); err == nil {
		t.Fatal("prefix version v0.1.1 matched v0.1.10")
	}
	prerelease := writeScript("pre", "neutrino v0.1.10-rc1 (linux/amd64)")
	if err := VerifyVersion(prerelease, "v0.1.10"); err == nil {
		t.Fatal("prerelease matched the final version")
	}
	garbage := writeScript("garbage", "neutrino version 0.1.10")
	if err := VerifyVersion(garbage, "v0.1.10"); err == nil {
		t.Fatal("unstructured version output accepted")
	}
	if err := VerifyVersion(v110, ""); err == nil {
		t.Fatal("empty expected version accepted")
	}
}

func TestVerifyDownloadedRequiresChecksums(t *testing.T) {
	dir := t.TempDir()
	asset := filepath.Join(dir, "neu-linux-amd64")
	if err := os.WriteFile(asset, []byte("new binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	sum, err := fileSHA256(asset)
	if err != nil {
		t.Fatal(err)
	}
	var checksums string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(checksums))
	}))
	defer srv.Close()

	ctx := context.Background()
	if err := verifyDownloaded(ctx, srv.Client(), "", "neu-linux-amd64", asset, "", "en"); err == nil {
		t.Fatal("missing checksums.txt was accepted")
	}

	checksums = sum + "  other-asset\n"
	if err := verifyDownloaded(ctx, srv.Client(), srv.URL, "neu-linux-amd64", asset, "", "en"); err == nil {
		t.Fatal("checksums without the asset were accepted")
	}

	checksums = strings.Repeat("0", 64) + "  neu-linux-amd64\n"
	if err := verifyDownloaded(ctx, srv.Client(), srv.URL, "neu-linux-amd64", asset, "", "en"); err == nil {
		t.Fatal("wrong checksum was accepted")
	}

	checksums = sum + "  neu-linux-amd64\n"
	if err := verifyDownloaded(ctx, srv.Client(), srv.URL, "neu-linux-amd64", asset, "", "en"); err != nil {
		t.Fatalf("valid checksum rejected: %v", err)
	}
}

func TestAssetName(t *testing.T) {
	if got := AssetName("linux", "arm64"); got != "neu-linux-arm64" {
		t.Fatalf("asset name = %q", got)
	}
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func TestLatestErrorLanguage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer srv.Close()
	c := NewClient("owner/repo")
	c.APIBase = srv.URL
	c.HTTP = srv.Client()
	ctx := context.Background()

	c.Lang = i18n.EN
	if _, err := c.Latest(ctx); err == nil || err.Error() != i18n.T(i18n.EN, "update.no_release", c.Repo) {
		t.Fatalf("English error = %v", err)
	}
	c.Lang = i18n.ZH
	_, err := c.Latest(ctx)
	if err == nil || !strings.Contains(err.Error(), "没有可见的 release") {
		t.Fatalf("Chinese error = %v", err)
	}
	// An unset language means English, not Chinese or a raw key.
	c.Lang = ""
	if _, err := c.Latest(ctx); err == nil || err.Error() != i18n.T(i18n.EN, "update.no_release", c.Repo) {
		t.Fatalf("default-language error = %v", err)
	}
}
