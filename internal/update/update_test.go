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
	"testing"
	"time"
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
