// Package update implements version comparison and self-upgrade for neutrino.
//
// Hub binaries are published on GitHub releases (tag vX.Y.Z). The same package
// is used by `neu update`, by the hub when it upgrades itself, and by nodes
// when the hub pushes them a new binary over /download/neu.
package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// DefaultRepo is the GitHub repository that publishes releases.
const DefaultRepo = "kanson1996/neutrino"

// Repo returns the release repository, overridable for forks or mirrors.
func Repo() string {
	if v := strings.TrimSpace(os.Getenv("NEUTRINO_UPDATE_REPO")); v != "" {
		return v
	}
	return DefaultRepo
}

// Disabled reports whether remote update checks are turned off.
func Disabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("NEUTRINO_DISABLE_UPDATE_CHECK")))
	return v == "1" || v == "true" || v == "yes"
}

type Release struct {
	Version     string
	Notes       string
	URL         string
	PublishedAt time.Time
	assets      map[string]string
}

type Status struct {
	Current     string    `json:"current"`
	Commit      string    `json:"commit,omitempty"`
	Latest      string    `json:"latest,omitempty"`
	Available   bool      `json:"available"`
	Dev         bool      `json:"dev,omitempty"`
	Notes       string    `json:"notes,omitempty"`
	URL         string    `json:"url,omitempty"`
	PublishedAt time.Time `json:"published_at,omitempty"`
	CheckedAt   time.Time `json:"checked_at"`
	Asset       string    `json:"asset,omitempty"`
}

// Client talks to the GitHub releases API.
type Client struct {
	Repo    string
	APIBase string
	HTTP    *http.Client
	Token   string
}

func NewClient(repo string) *Client {
	if strings.TrimSpace(repo) == "" {
		repo = Repo()
	}
	token := os.Getenv("NEUTRINO_GITHUB_TOKEN")
	if token == "" {
		// Convenient in CI and for private repositories.
		token = os.Getenv("GITHUB_TOKEN")
	}
	return &Client{
		Repo:    repo,
		APIBase: apiBase(),
		HTTP:    &http.Client{Timeout: 20 * time.Second},
		Token:   token,
	}
}

func apiBase() string {
	if v := strings.TrimSpace(os.Getenv("NEUTRINO_UPDATE_API")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.github.com"
}

func (c *Client) Latest(ctx context.Context) (Release, error) {
	if Disabled() {
		return Release{}, fmt.Errorf("更新检查已关闭（NEUTRINO_DISABLE_UPDATE_CHECK）")
	}
	url := fmt.Sprintf("%s/repos/%s/releases/latest", c.APIBase, c.Repo)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "neutrino-updater")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Release{}, fmt.Errorf("%s 没有可见的 release：私有仓库请设置 NEUTRINO_GITHUB_TOKEN（或 GITHUB_TOKEN）；或者还没有打 tag 发布", c.Repo)
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Release{}, fmt.Errorf("查询最新版本失败：%s %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var payload struct {
		TagName     string    `json:"tag_name"`
		Body        string    `json:"body"`
		HTMLURL     string    `json:"html_url"`
		PublishedAt time.Time `json:"published_at"`
		Assets      []struct {
			Name    string `json:"name"`
			APIURL  string `json:"url"`
			Browser string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return Release{}, err
	}
	if payload.TagName == "" {
		return Release{}, fmt.Errorf("最新 release 没有 tag")
	}
	rel := Release{
		Version: payload.TagName, Notes: payload.Body, URL: payload.HTMLURL,
		PublishedAt: payload.PublishedAt, assets: map[string]string{},
	}
	for _, a := range payload.Assets {
		// The API asset URL works for private repositories (with a token) and
		// redirects to a signed URL; the browser URL needs a session cookie.
		rel.assets[a.Name] = firstNonEmpty(a.APIURL, a.Browser)
	}
	return rel, nil
}

// AssetName is the release asset name for a platform.
func AssetName(goos, goarch string) string { return "neu-" + goos + "-" + goarch }

// Check compares the running version with the newest release.
func (c *Client) Check(ctx context.Context, current, commit, goos, goarch string) (Status, error) {
	rel, err := c.Latest(ctx)
	if err != nil {
		return Status{Current: current, Commit: commit, CheckedAt: time.Now()}, err
	}
	return statusFor(rel, current, commit, goos, goarch), nil
}

func statusFor(rel Release, current, commit, goos, goarch string) Status {
	st := Status{
		Current: current, Commit: commit, Latest: rel.Version,
		Notes: rel.Notes, URL: rel.URL, PublishedAt: rel.PublishedAt,
		CheckedAt: time.Now(), Dev: IsDev(current),
	}
	if rel.Version == "" {
		return st
	}
	st.Available = CompareVersions(rel.Version, current) > 0 && !st.Dev
	st.Asset = AssetName(goos, goarch)
	if _, ok := rel.assets[st.Asset]; !ok {
		st.Asset = ""
	}
	return st
}

// IsDev reports whether the build has no release version baked in.
func IsDev(v string) bool {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	return v == "" || v == "dev" || v == "unknown"
}

// CompareVersions returns >0 when a is newer than b, <0 when older and 0 when
// equal/unparseable. Leading "v" and prerelease suffixes are handled.
func CompareVersions(a, b string) int {
	an, apre, aok := parseVersion(a)
	bn, bpre, bok := parseVersion(b)
	if !aok || !bok {
		return 0
	}
	for i := 0; i < 3; i++ {
		if an[i] != bn[i] {
			if an[i] > bn[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case apre == "" && bpre == "":
		return 0
	case apre == "":
		return 1
	case bpre == "":
		return -1
	case apre == bpre:
		return 0
	case apre > bpre:
		return 1
	default:
		return -1
	}
}

func parseVersion(v string) ([3]int, string, bool) {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "v"))
	if v == "" || v == "dev" {
		return [3]int{}, "", false
	}
	core, pre, _ := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	var out [3]int
	for i := 0; i < 3; i++ {
		if i >= len(parts) {
			return [3]int{}, "", false
		}
		// Ignore build metadata such as +dirty.
		num, err := strconv.Atoi(strings.SplitN(parts[i], "+", 2)[0])
		if err != nil {
			return [3]int{}, "", false
		}
		out[i] = num
	}
	return out, pre, true
}

// Newer reports whether latest is greater than current and both are parseable.
func Newer(latest, current string) bool {
	if IsDev(latest) || IsDev(current) {
		return false
	}
	return CompareVersions(latest, current) > 0
}

// Download fetches url into dest (mode 0755). token is optional and is only
// needed for private release assets.
func Download(ctx context.Context, client *http.Client, url, dest, token string) error {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "neutrino-updater")
	req.Header.Set("Accept", "application/octet-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载失败：%s", resp.Status)
	}
	tmp := dest + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 512<<20)); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dest)
}

// FetchChecksums downloads a sha256sum-style checksums file.
func FetchChecksums(ctx context.Context, client *http.Client, url, token string) (map[string]string, error) {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载校验和失败：%s", resp.Status)
	}
	sums := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<20))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		sums[filepath.Base(strings.TrimPrefix(fields[1], "*"))] = strings.ToLower(fields[0])
	}
	return sums, sc.Err()
}

// VerifyChecksum compares the sha256 of path with want (hex).
func VerifyChecksum(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(want)) {
		return fmt.Errorf("校验和不匹配（期望 %s，实际 %s）", want, got)
	}
	return nil
}

// VerifyVersion runs the downloaded binary and makes sure its `neutrino
// version` output names exactly want. Token matching is deliberate: v0.1.10
// must not satisfy v0.1.1, and a prerelease token must not satisfy the final
// version.
func VerifyVersion(path, want string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("新二进制无法运行：%v %s", err, strings.TrimSpace(string(out)))
	}
	want = strings.TrimPrefix(strings.TrimSpace(want), "v")
	if want == "" {
		return fmt.Errorf("期望版本为空")
	}
	firstLine := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	fields := strings.Fields(firstLine)
	if len(fields) < 2 || fields[0] != "neutrino" {
		return fmt.Errorf("无法解析新二进制的版本输出：%s", firstLine)
	}
	got := strings.TrimPrefix(fields[1], "v")
	if got != want {
		return fmt.Errorf("新二进制版本不符（期望 %s，实际 %s）：%s", want, got, firstLine)
	}
	return nil
}

// verifyDownloaded enforces the release's checksums file. Releases always
// publish checksums.txt; a missing file or an unlisted asset is treated as a
// failed verification rather than silently skipping the check.
func verifyDownloaded(ctx context.Context, client *http.Client, sumsURL, asset, path, token string) error {
	if sumsURL == "" {
		return fmt.Errorf("release 缺少 checksums.txt，拒绝安装")
	}
	sums, err := FetchChecksums(ctx, client, sumsURL, token)
	if err != nil {
		return err
	}
	want, ok := sums[asset]
	if !ok || strings.TrimSpace(want) == "" {
		return fmt.Errorf("checksums.txt 中没有 %s，拒绝安装", asset)
	}
	return VerifyChecksum(path, want)
}

// ReplaceExecutable atomically swaps newPath into place of the running binary,
// keeping the previous one as <exe>.old for rollback.
func ReplaceExecutable(newPath string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	backup := exe + ".old"
	_ = os.Remove(backup)
	if err := os.Rename(exe, backup); err != nil {
		return "", fmt.Errorf("备份旧二进制失败：%w", err)
	}
	if err := os.Rename(newPath, exe); err != nil {
		_ = os.Rename(backup, exe)
		return "", fmt.Errorf("替换二进制失败：%w", err)
	}
	return backup, nil
}

// Install replaces the running binary with the downloaded one at path.
func Install(path, wantVersion string) (string, error) {
	if err := os.Chmod(path, 0o755); err != nil {
		return "", err
	}
	if err := VerifyVersion(path, wantVersion); err != nil {
		return "", err
	}
	return ReplaceExecutable(path)
}

// ReExec replaces the current process with the (already upgraded) binary.
func ReExec() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	args := append([]string{exe}, os.Args[1:]...)
	return syscall.Exec(exe, args, os.Environ())
}

// SelfUpdate downloads the latest release for this platform and replaces the
// running binary. The caller decides when to ReExec.
func (c *Client) SelfUpdate(ctx context.Context, current, commit string, force bool) (Status, error) {
	rel, err := c.Latest(ctx)
	if err != nil {
		return Status{Current: current, Commit: commit, CheckedAt: time.Now()}, err
	}
	st := statusFor(rel, current, commit, runtime.GOOS, runtime.GOARCH)
	if !st.Available && !(force && !IsDev(st.Latest) && st.Latest != current) {
		return st, fmt.Errorf("已经是最新版本 %s", DisplayVersion(current))
	}
	if st.Asset == "" {
		return st, fmt.Errorf("最新版本 %s 没有 %s 的二进制", st.Latest, AssetName(runtime.GOOS, runtime.GOARCH))
	}
	dlURL := rel.assets[st.Asset]
	if dlURL == "" {
		return st, fmt.Errorf("最新版本缺少 %s 资产", st.Asset)
	}
	exe, err := os.Executable()
	if err != nil {
		return st, err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	tmp := exe + ".new"
	defer os.Remove(tmp)
	if err := Download(ctx, c.HTTP, dlURL, tmp, c.Token); err != nil {
		return st, err
	}
	if err := verifyDownloaded(ctx, c.HTTP, rel.assets["checksums.txt"], st.Asset, tmp, c.Token); err != nil {
		return st, err
	}
	if _, err := Install(tmp, st.Latest); err != nil {
		return st, err
	}
	return st, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// DisplayVersion normalizes a version for UI output (no leading v).
func DisplayVersion(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "dev"
	}
	return strings.TrimPrefix(v, "v")
}
