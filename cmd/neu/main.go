package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/hub"
	"github.com/kanson1996/neutrino/internal/node"
	"github.com/kanson1996/neutrino/internal/protocol"
	upd "github.com/kanson1996/neutrino/internal/update"
)

func main() {
	// `go install ...@v0.2.0` does not run the Makefile, so ldflags alone
	// would leave every such binary reporting "dev". Resolve once at startup,
	// before any hub/node/CLI code reads protocol.Version or protocol.Commit.
	bi, _ := debug.ReadBuildInfo()
	protocol.Version, protocol.Commit = resolveBuildInfo(protocol.Version, protocol.Commit, bi)

	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "hub":
		err = hubCmd(os.Args[2:])
	case "node":
		err = nodeCmd(os.Args[2:])
	case "hook":
		err = hookCmd(os.Args[2:])
	case "hooks":
		err = hooksCmd(os.Args[2:])
	case "status":
		err = statusCmd(os.Args[2:])
	case "attach":
		err = attachCmd(os.Args[2:])
	case "doctor":
		err = doctorCmd(os.Args[2:])
	case "update":
		err = updateCmd(os.Args[2:])
	case "version", "--version", "-v":
		fmt.Println(versionLine())
	case "help", "-h", "--help":
		usage()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "neutrino:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`neutrino — Claude Code 的遥控器

usage:
  neu hub init     [--listen 127.0.0.1:8787] [--public-url URL] [--domain DOMAIN] [--trusted-proxies CIDRS] [--force]
  neu hub serve    [--config PATH]
  neu hub passwd   [--config PATH]
  neu node join    --hub URL --code CODE [--name NAME] [--roots PATH,PATH]
  neu node serve   [--config PATH]
  neu hooks install|uninstall [--settings PATH] [--config PATH]
  neu hook         [--config PATH]          (Claude Code 调用，不手动运行)
  neu status       [--config PATH]
  neu attach <id>  [--config PATH]
  neu doctor       [--config PATH]
  neu update       [--check] [--force] [--repo OWNER/NAME]
  neu version
`)
}

func versionLine() string {
	line := "neutrino " + protocol.Version
	if protocol.Commit != "" {
		line += " (" + protocol.Commit + ")"
	}
	return line + " " + runtime.GOOS + "/" + runtime.GOARCH
}

// resolveBuildInfo fills version metadata when the binary was built without
// ldflags (notably `go install module/cmd/neu@v0.2.0`). Explicit ldflags win;
// `go install` records the module version in Main.Version and `go build` from
// a checkout records vcs.revision. "(devel)", empty and missing values keep
// the current "dev" placeholder.
func resolveBuildInfo(ldVersion, ldCommit string, bi *debug.BuildInfo) (string, string) {
	version, commit := ldVersion, ldCommit
	if bi != nil {
		if version == "" || version == "dev" {
			if v := bi.Main.Version; v != "" && v != "(devel)" {
				version = v
			}
		}
		if commit == "" {
			for _, s := range bi.Settings {
				if s.Key != "vcs.revision" || s.Value == "" {
					continue
				}
				commit = s.Value
				if len(commit) > 7 {
					commit = commit[:7]
				}
				break
			}
		}
	}
	if version == "" {
		version = "dev"
	}
	return version, commit
}

func updateCmd(args []string) error {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	check := fs.Bool("check", false, "only check for a newer release")
	force := fs.Bool("force", false, "install the latest release even for dev or same version")
	repo := fs.String("repo", upd.Repo(), "GitHub releases repository (owner/name)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	client := upd.NewClient(*repo)
	fmt.Println("当前版本:", versionLine())

	if *check {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		st, err := client.Check(ctx, protocol.Version, protocol.Commit, runtime.GOOS, runtime.GOARCH)
		if st.Latest != "" {
			fmt.Println("最新版本:", upd.DisplayVersion(st.Latest), st.PublishedAt.Local().Format("2006-01-02"))
		}
		if err != nil {
			return err
		}
		switch {
		case st.Available:
			fmt.Printf("可升级：%s -> %s\n", upd.DisplayVersion(st.Current), st.Latest)
			if st.URL != "" {
				fmt.Println("发布说明:", st.URL)
			}
		case st.Dev:
			fmt.Println("这是开发构建（dev），不会自动覆盖；需要时用 --force")
		default:
			fmt.Println("已经是最新版本")
		}
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	done, err := client.SelfUpdate(ctx, protocol.Version, protocol.Commit, *force)
	if done.Latest != "" {
		fmt.Println("最新版本:", upd.DisplayVersion(done.Latest))
	}
	if err != nil {
		return err
	}
	fmt.Printf("已升级：%s -> %s（旧版本备份为 <exe>.old）\n", upd.DisplayVersion(done.Current), upd.DisplayVersion(done.Latest))
	fmt.Println("重启服务后生效：systemctl --user restart neu-node，或重启 hub 进程")
	return nil
}

func configFlag(fs *flag.FlagSet, def string) *string {
	return fs.String("config", def, "config file")
}

func loadHub(path string) (*config.HubConfig, error) {
	if path == "" {
		path = config.HubPath()
	}
	return config.LoadHub(path)
}

func loadNode(path string) (*config.NodeConfig, error) {
	if path == "" {
		path = config.NodePath()
	}
	return config.LoadNode(path)
}

func hubCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: neu hub init|serve|passwd")
	}
	switch args[0] {
	case "init":
		return hubInit(args[1:])
	case "serve":
		return hubServe(args[1:])
	case "passwd":
		return hubPasswd(args[1:])
	default:
		return fmt.Errorf("unknown hub command %q", args[0])
	}
}

func hubInit(args []string) error {
	fs := flag.NewFlagSet("hub init", flag.ContinueOnError)
	path := configFlag(fs, config.HubPath())
	listen := fs.String("listen", config.DefaultHubListen, "HTTP listen address")
	publicURL := fs.String("public-url", "", "public URL (https://hub.example.com)")
	domain := fs.String("domain", "", "enable built-in autocert for this domain")
	dataDir := fs.String("data-dir", config.DataDir(), "data directory")
	force := fs.Bool("force", false, "overwrite an existing config")
	password := fs.String("password", "", "admin password (default: generate)")
	trustedProxies := fs.String("trusted-proxies", "", "comma-separated trusted proxy IPs/CIDRs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*force {
		if _, err := os.Stat(*path); err == nil {
			return fmt.Errorf("config already exists: %s (use --force to overwrite)", *path)
		}
	}
	pass := *password
	if pass == "" {
		pass = auth.RandomPassword(16)
	}
	if len(pass) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		return err
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return fmt.Errorf("generate VAPID keys: %w", err)
	}
	pubURL := strings.TrimRight(*publicURL, "/")
	if pubURL == "" {
		if *domain != "" {
			pubURL = "https://" + *domain
		} else {
			host, port, err := net.SplitHostPort(*listen)
			if err == nil && (host == "" || host == "0.0.0.0" || host == "::") {
				host = "127.0.0.1"
			}
			if err == nil {
				pubURL = "http://" + net.JoinHostPort(host, port)
			} else {
				pubURL = "http://" + *listen
			}
		}
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return err
	}
	var proxies []string
	for _, item := range strings.Split(*trustedProxies, ",") {
		if item = strings.TrimSpace(item); item != "" {
			proxies = append(proxies, item)
		}
	}
	cfg := &config.HubConfig{
		Listen: *listen, PublicURL: pubURL, Domain: *domain, DataDir: *dataDir,
		AdminHash: hash, CookieSecret: auth.RandomToken(32),
		VAPIDPublicKey: pub, VAPIDPrivateKey: priv, Owner: "default",
		TrustedProxies: proxies,
	}
	if err := config.SaveHub(*path, cfg); err != nil {
		return err
	}
	fmt.Printf("hub config: %s\n", *path)
	fmt.Printf("public url: %s\n", pubURL)
	fmt.Printf("data dir:   %s\n", *dataDir)
	fmt.Printf("admin password: %s\n\n", pass)
	fmt.Println("Save this password now; it is not stored in plain text.")
	fmt.Println("Next: neu hub serve")
	return nil
}

func hubServe(args []string) error {
	fs := flag.NewFlagSet("hub serve", flag.ContinueOnError)
	path := configFlag(fs, config.HubPath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadHub(*path)
	if err != nil {
		return err
	}
	srv, err := hub.New(cfg)
	if err != nil {
		return err
	}
	defer srv.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return srv.Run(ctx)
}

func hubPasswd(args []string) error {
	fs := flag.NewFlagSet("hub passwd", flag.ContinueOnError)
	path := configFlag(fs, config.HubPath())
	password := fs.String("password", "", "new password (default: generate)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadHub(*path)
	if err != nil {
		return err
	}
	pass := *password
	if pass == "" {
		pass = auth.RandomPassword(16)
	}
	if len(pass) < 8 {
		return errors.New("password must be at least 8 characters")
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		return err
	}
	cfg.AdminHash = hash
	// Changing the password must also invalidate cookies signed with the old
	// secret. SaveHub writes atomically (tmp + rename). The running hub loads
	// its config at startup, so restart `neu hub serve` to apply both changes.
	cfg.CookieSecret = auth.RandomToken(32)
	if err := config.SaveHub(*path, cfg); err != nil {
		return err
	}
	fmt.Printf("password updated; new password: %s\n", pass)
	fmt.Println("All existing sessions and logins will be signed out after the hub restarts.")
	return nil
}

func nodeCmd(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: neu node join|serve")
	}
	switch args[0] {
	case "join":
		return nodeJoin(args[1:])
	case "serve":
		return nodeServe(args[1:])
	default:
		return fmt.Errorf("unknown node command %q", args[0])
	}
}

func nodeJoin(args []string) error {
	fs := flag.NewFlagSet("node join", flag.ContinueOnError)
	hubURL := fs.String("hub", "", "hub URL")
	code := fs.String("code", "", "one-time enrollment code")
	name := fs.String("name", "", "node name")
	path := configFlag(fs, config.NodePath())
	dataDir := fs.String("data-dir", config.DataDir(), "node data directory")
	claudeBin := fs.String("claude-bin", "claude", "claude binary")
	claudeDir := fs.String("claude-dir", config.ClaudeDirDefault(), "Claude config directory")
	tmuxBin := fs.String("tmux-bin", "tmux", "tmux binary")
	hookListen := fs.String("hook-listen", "", "local hook listen address (default: unix socket in data dir)")
	roots := fs.String("roots", "", "comma-separated allowed project roots (default: home)")
	autoUpdate := fs.Bool("auto-update", false, "upgrade this node automatically when the hub has a newer release")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *hookListen == "" {
		*hookListen = "unix:" + filepath.Join(*dataDir, "hook.sock")
	}
	if *hubURL == "" || *code == "" {
		return errors.New("--hub and --code are required")
	}
	nodeName := *name
	if nodeName == "" {
		nodeName, _ = os.Hostname()
	}
	host, _ := os.Hostname()
	body, _ := json.Marshal(protocol.EnrollRequest{
		Code: strings.TrimSpace(*code), Name: nodeName, Hostname: host,
		OS: runtimeOS(), Arch: runtimeArch(), Version: protocol.Version,
	})
	client := &http.Client{Timeout: 20 * time.Second}
	url := strings.TrimRight(*hubURL, "/") + "/api/enroll"
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return errors.New(e.Error)
	}
	var er protocol.EnrollResponse
	if err := json.Unmarshal(raw, &er); err != nil {
		return err
	}
	allowed := []string{config.HomeDir()}
	if strings.TrimSpace(*roots) != "" {
		allowed = nil
		for _, p := range strings.Split(*roots, ",") {
			if p = strings.TrimSpace(p); p != "" {
				allowed = append(allowed, p)
			}
		}
	}
	cfg := &config.NodeConfig{
		HubURL: strings.TrimRight(*hubURL, "/"), NodeID: er.NodeID, Token: er.Token,
		Name: nodeName, DataDir: *dataDir, ClaudeBin: *claudeBin, ClaudeDir: *claudeDir,
		TmuxBin: *tmuxBin, HookListen: *hookListen, HookToken: auth.RandomToken(24),
		AllowedRoots: allowed, AutoUpdate: *autoUpdate,
	}
	if err := os.MkdirAll(*dataDir, 0o700); err != nil {
		return err
	}
	if err := config.SaveNode(*path, cfg); err != nil {
		return err
	}
	fmt.Printf("node: %s (%s)\n", nodeName, er.NodeID)
	fmt.Printf("config: %s\n", *path)
	fmt.Printf("hub: %s\n\n", er.HubURL)
	fmt.Println("Next: neu node serve")
	return nil
}

func nodeServe(args []string) error {
	fs := flag.NewFlagSet("node serve", flag.ContinueOnError)
	path := configFlag(fs, config.NodePath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadNode(*path)
	if err != nil {
		return err
	}
	n, err := node.New(cfg)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return n.Run(ctx)
}

func hookCmd(args []string) error {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	path := configFlag(fs, config.NodePath())
	_ = fs.String("marker", "", "internal marker")
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return nil
	}
	_ = path
	cfg, err := loadNode(*path)
	if err != nil {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil || len(body) == 0 {
		return nil
	}
	// Headless runs (e.g. daily report generation) set this so synthetic
	// sessions never reach the inbox. Read stdin first so Claude's hook write
	// does not hit a closed pipe.
	if os.Getenv("NEUTRINO_HOOK_DISABLED") != "" {
		return nil
	}
	addr := cfg.HookListen
	client := &http.Client{Timeout: 800 * time.Millisecond}
	hookURL := ""
	if strings.HasPrefix(addr, "unix:") {
		socket := strings.TrimPrefix(addr, "unix:")
		hookURL = "http://neutrino/hook"
		client.Transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", socket)
		}}
	} else {
		if strings.HasPrefix(addr, ":") {
			addr = "127.0.0.1" + addr
		}
		hookURL = "http://" + addr + "/hook"
	}
	req, err := http.NewRequest(http.MethodPost, hookURL, strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Neu-Hook-Token", cfg.HookToken)
	if resp, err := client.Do(req); err == nil {
		_ = resp.Body.Close()
	}
	return nil
}

func hooksCmd(args []string) error {
	if len(args) == 0 || (args[0] != "install" && args[0] != "uninstall") {
		return errors.New("usage: neu hooks install|uninstall [--settings PATH] [--config PATH]")
	}
	action := args[0]
	fs := flag.NewFlagSet("hooks "+action, flag.ContinueOnError)
	settings := fs.String("settings", "", "Claude Code settings.json (default: <claude-dir>/settings.json)")
	cfgPath := configFlag(fs, config.NodePath())
	bin := fs.String("bin", "", "neu binary (default: current executable)")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if *settings == "" {
		*settings = nodeHooksPath()
		if cfg, err := loadNode(*cfgPath); err == nil && cfg.ClaudeDir != "" {
			*settings = filepath.Join(cfg.ClaudeDir, "settings.json")
		}
	}
	if action == "install" {
		exe := *bin
		if exe == "" {
			exe, _ = os.Executable()
		}
		path, changed, err := node.InstallHooks(exe, *cfgPath, *settings)
		if err != nil {
			return err
		}
		if changed {
			fmt.Printf("hooks installed in %s (backup created)\n", path)
		} else {
			fmt.Printf("hooks already installed in %s\n", path)
		}
		return nil
	}
	changed, err := node.UninstallHooks(*settings)
	if err != nil {
		return err
	}
	if changed {
		fmt.Println("hooks removed")
	} else {
		fmt.Println("no neutrino hooks found")
	}
	return nil
}

func statusCmd(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	path := configFlag(fs, config.NodePath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadNode(*path)
	if err != nil {
		return err
	}
	m, err := node.NewManager(cfg)
	if err != nil {
		return err
	}
	list, err := m.List()
	if err != nil {
		return err
	}
	for _, s := range list {
		short := s.ID
		if len(short) > 8 {
			short = short[:8]
		}
		fmt.Printf("%-8s %-8s %-20s %s\n", s.Status, short, s.Title, s.Cwd)
	}
	return nil
}

func attachCmd(args []string) error {
	fs := flag.NewFlagSet("attach", flag.ContinueOnError)
	path := configFlag(fs, config.NodePath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return errors.New("usage: neu attach <session-id>")
	}
	cfg, err := loadNode(*path)
	if err != nil {
		return err
	}
	id := fs.Arg(0)
	name := "neu-" + id
	if len(id) >= 8 {
		name = "neu-" + id[:8]
	}
	cmd := exec.Command(cfg.TmuxBin, "attach-session", "-t", name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

func doctorCmd(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	path := configFlag(fs, config.NodePath())
	if err := fs.Parse(args); err != nil {
		return err
	}
	fmt.Printf("platform:    %s/%s\n", runtime.GOOS, runtime.GOARCH)
	cfg, err := loadNode(*path)
	if err != nil {
		fmt.Printf("node config: MISSING (%v)\n", err)
	} else {
		fmt.Printf("node config: OK (%s)\n", *path)
		fmt.Printf("node id:     %s\n", cfg.NodeID)
		fmt.Printf("hub:         %s\n", cfg.HubURL)
	}
	for _, b := range []string{"tmux", "claude"} {
		if p, err := exec.LookPath(b); err == nil {
			fmt.Printf("%-12s %s\n", b+":", p)
		} else {
			fmt.Printf("%-12s MISSING\n", b+":")
		}
	}
	settings := nodeHooksPath()
	if cfg != nil && cfg.ClaudeDir != "" {
		settings = filepath.Join(cfg.ClaudeDir, "settings.json")
	}
	if b, err := os.ReadFile(settings); err == nil && strings.Contains(string(b), "neutrino-hook-v1") {
		fmt.Printf("hooks:       installed (%s)\n", settings)
	} else {
		fmt.Printf("hooks:       not installed (%s)\n", settings)
	}
	if cfg != nil {
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Get(strings.TrimRight(cfg.HubURL, "/") + "/healthz")
		if err != nil {
			fmt.Printf("hub health:  FAIL (%v)\n", err)
		} else {
			_ = resp.Body.Close()
			fmt.Printf("hub health:  %s\n", resp.Status)
		}
	}
	return nil
}

func nodeHooksPath() string {
	return filepath.Join(config.ClaudeDirDefault(), "settings.json")
}

func runtimeOS() string   { return runtime.GOOS }
func runtimeArch() string { return runtime.GOARCH }
