package hub

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
	"github.com/kanson1996/neutrino/internal/web"
)

const sessionCookie = "neu_session"

const (
	loginWindow        = 5 * time.Minute
	loginMaxFailures   = 10
	loginVerifyWorkers = 3
	enrollWindow       = time.Minute
	enrollMaxFailures  = 10
)

type Server struct {
	cfg            *config.HubConfig
	st             *store.Store
	reg            *Registry
	push           *Pusher
	cookieSecret   []byte
	publicURL      string
	limiter        *loginLimiter
	enrollLimiter  *loginLimiter
	loginSem       chan struct{}
	trustedProxies []netip.Prefix
	streams        *streamRegistry
	jobs           *reportJobs
	updates        *updateState
	nodeWrites     *nodePersistThrottle
	lang           atomic.Value // string: "en" or "zh"
}

func New(cfg *config.HubConfig) (*Server, error) {
	if cfg.CookieSecret == "" {
		return nil, errors.New("cookie secret is empty")
	}
	if cfg.DataDir == "" {
		return nil, errors.New("data dir is empty")
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "hub.db"))
	if err != nil {
		return nil, err
	}
	proxies, err := parseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	s := &Server{
		cfg:            cfg,
		st:             st,
		reg:            NewRegistry(),
		cookieSecret:   []byte(cfg.CookieSecret),
		publicURL:      strings.TrimRight(cfg.PublicURL, "/"),
		limiter:        newLoginLimiter(),
		enrollLimiter:  newFailureLimiter(enrollMaxFailures, enrollWindow),
		loginSem:       make(chan struct{}, loginVerifyWorkers),
		trustedProxies: proxies,
		streams:        newStreamRegistry(),
		jobs:           newReportJobs(),
		updates:        newUpdateState(),
		nodeWrites:     newNodePersistThrottle(),
	}
	s.push = NewPusher(cfg, st)
	s.reg.SetHandlers(s.handleNodeEvent, s.handleNodeTerminal, s.handleNodeHello)
	s.reg.SetOffline(s.streams.closeNode)
	storedLang, err := st.GetLang()
	if err != nil {
		log.Printf("read language setting: %v", err)
		storedLang = i18n.EN
	}
	s.setLang(storedLang)
	return s, nil
}

func (s *Server) Close() error { return s.st.Close() }

// Lang returns the hub's stored server language ("en" or "zh"). It is used for
// asynchronous copy (notifications, node messages, background update checks)
// and as the fallback when a request carries no Accept-Language header.
func (s *Server) Lang() string {
	if v, ok := s.lang.Load().(string); ok && v != "" {
		return v
	}
	return i18n.EN
}

func (s *Server) setLang(lang string) string {
	l := i18n.Normalize(lang)
	if l == "" {
		l = i18n.EN
	}
	s.lang.Store(l)
	return l
}

// requestLang negotiates the language for one HTTP request: the first
// Accept-Language tag wins (zh* -> zh, anything else -> en), and a request
// without the header uses the stored server language.
func (s *Server) requestLang(r *http.Request) string {
	raw := r.Header.Get("Accept-Language")
	if raw == "" {
		return s.Lang()
	}
	for _, part := range strings.Split(raw, ",") {
		tag := part
		if i := strings.IndexByte(tag, ';'); i >= 0 {
			tag = tag[:i]
		}
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if lang := i18n.Normalize(tag); lang != "" {
			return lang
		}
	}
	return i18n.EN
}

// handleSetLang persists the language choice and tells every connected node so
// their notifications and RPC errors switch immediately.
func (s *Server) handleSetLang(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	var body struct {
		Lang string `json:"lang"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.invalid_request"))
		return
	}
	value := strings.ToLower(strings.TrimSpace(body.Lang))
	if value != i18n.EN && value != i18n.ZH {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.lang_invalid"))
		return
	}
	if err := s.st.SetLang(value); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.setLang(value)
	s.broadcastLang(value)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "lang": value})
}

func (s *Server) broadcastLang(lang string) {
	for _, id := range s.reg.IDs() {
		if err := s.reg.Send(id, &protocol.Envelope{Type: "lang", Lang: lang}); err != nil {
			log.Printf("send lang to node %s: %v", id, err)
		}
	}
}

// nodeError localizes hub-generated node connectivity errors; errors returned
// by a node are already in the node's own language and pass through.
func nodeError(lang string, err error) string {
	var offline *NodeOfflineError
	if errors.As(err, &offline) {
		return i18n.T(lang, "hub.err.node_is_offline")
	}
	return err.Error()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": protocol.Version, "commit": protocol.Commit})
	})
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.auth(s.handleLogout))
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("GET /api/config", s.auth(s.handleConfig))
	mux.HandleFunc("PUT /api/settings/lang", s.auth(s.handleSetLang))
	mux.HandleFunc("GET /api/summary", s.auth(s.handleSummary))
	mux.HandleFunc("GET /api/nodes", s.auth(s.handleNodes))
	mux.HandleFunc("GET /api/sessions", s.auth(s.handleSessions))
	mux.HandleFunc("POST /api/sessions", s.auth(s.handleCreateSession))
	mux.HandleFunc("GET /api/sessions/{node}/{id}/messages", s.auth(s.handleMessages))
	mux.HandleFunc("POST /api/sessions/{node}/{id}/resume", s.auth(s.handleResume))
	mux.HandleFunc("POST /api/sessions/{node}/{id}/input", s.auth(s.handleInput))
	mux.HandleFunc("POST /api/sessions/{node}/{id}/keys", s.auth(s.handleKeys))
	mux.HandleFunc("POST /api/sessions/{node}/{id}/stop", s.auth(s.handleStop))
	mux.HandleFunc("GET /api/sessions/{node}/{id}/pane", s.auth(s.handlePane))
	mux.HandleFunc("GET /api/inbox", s.auth(s.handleInbox))
	mux.HandleFunc("POST /api/inbox/{id}/read", s.auth(s.handleReadNotification))
	mux.HandleFunc("POST /api/reports/generate", s.auth(s.handleGenerateReport))
	mux.HandleFunc("GET /api/reports/jobs/{id}", s.auth(s.handleReportJob))
	mux.HandleFunc("GET /api/reports/settings", s.auth(s.handleGetReportSettings))
	mux.HandleFunc("PUT /api/reports/settings", s.auth(s.handleSaveReportSettings))
	mux.HandleFunc("GET /api/update", s.auth(s.handleUpdateStatus))
	mux.HandleFunc("POST /api/update/apply", s.auth(s.handleUpdateApply))
	mux.HandleFunc("POST /api/nodes/{id}/update", s.auth(s.handleNodeUpdate))
	mux.HandleFunc("GET /api/reports", s.auth(s.handleListReports))
	mux.HandleFunc("GET /api/reports/{date}", s.auth(s.handleGetReport))
	mux.HandleFunc("PUT /api/reports/{date}", s.auth(s.handleSaveReport))
	mux.HandleFunc("GET /api/push/key", s.auth(s.handlePushKey))
	mux.HandleFunc("POST /api/push/subscribe", s.auth(s.handlePushSubscribe))
	mux.HandleFunc("POST /api/enroll-codes", s.auth(s.handleEnrollCode))
	mux.HandleFunc("POST /api/enroll", s.handleEnroll)
	mux.HandleFunc("GET /ws/node", s.handleNodeWS)
	mux.HandleFunc("GET /ws/terminal", s.handleTerminalWS)
	mux.HandleFunc("GET /install.sh", s.handleInstallScript)
	mux.HandleFunc("GET /download/neu", s.handleDownload)
	mux.Handle("/", s.staticHandler())
	return s.securityHeaders(mux)
}

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy",
			"default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; "+
				"script-src 'self'; connect-src 'self' ws: wss:; font-src 'self'; object-src 'none'; "+
				"base-uri 'none'; frame-ancestors 'none'; worker-src 'self'")
		if strings.HasPrefix(s.publicURL, "https://") || r.TLS != nil {
			h.Set("Strict-Transport-Security", "max-age=15552000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// newHubHTTPServer applies the hub's HTTP limits. WriteTimeout is left unset:
// WebSocket upgrades hijack the connection (clearing its deadlines), but the
// self-update handler can legitimately take minutes while downloading, so a
// short deadline would abort it. ReadTimeout, ReadHeaderTimeout, IdleTimeout
// and MaxHeaderBytes still bound slow clients and header floods.
func newHubHTTPServer(addr string, handler http.Handler, tlsConfig *tls.Config) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		TLSConfig:         tlsConfig,
		ReadTimeout:       30 * time.Second,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}

func (s *Server) Run(ctx context.Context) error {
	handler := s.Handler()
	go s.updateLoop(ctx)
	if s.cfg.PublicURL == "" {
		log.Printf("warning: public_url is not configured; links will use the request Host header. Set --public-url (or public_url in hub.json) to pin the hub address.")
	}
	if s.cfg.Domain == "" {
		srv := newHubHTTPServer(s.cfg.Listen, handler, nil)
		go func() {
			<-ctx.Done()
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdown)
		}()
		log.Printf("neutrino hub listening on http://%s", s.cfg.Listen)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}

	certDir := filepath.Join(s.cfg.DataDir, "certs")
	_ = os.MkdirAll(certDir, 0o700)
	m := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(s.cfg.Domain),
		Cache:      autocert.DirCache(certDir),
	}
	httpSrv := newHubHTTPServer(":80", m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://"+r.Host+r.URL.String(), http.StatusPermanentRedirect)
	})), nil)
	// Redirects finish immediately; bound slow readers here too.
	httpSrv.WriteTimeout = 30 * time.Second
	httpsSrv := newHubHTTPServer(":443", handler,
		&tls.Config{GetCertificate: m.GetCertificate, MinVersion: tls.VersionTLS12})
	go func() { _ = httpSrv.ListenAndServe() }()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpsSrv.Shutdown(shutdown)
		_ = httpSrv.Shutdown(shutdown)
	}()
	log.Printf("neutrino hub listening on https://%s", s.cfg.Domain)
	if err := httpsSrv.ListenAndServeTLS("", ""); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		lang := s.requestLang(r)
		if _, ok := s.currentUser(r); !ok {
			writeError(w, http.StatusUnauthorized, i18n.T(lang, "hub.err.login_required"))
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			writeError(w, http.StatusForbidden, i18n.T(lang, "hub.err.origin_not_allowed"))
			return
		}
		next(w, r)
	}
}

func (s *Server) currentUser(r *http.Request) (string, bool) {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return "", false
	}
	return auth.VerifySession(s.cookieSecret, c.Value)
}

func (s *Server) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}
	if s.publicURL != "" {
		if pu, err := url.Parse(s.publicURL); err == nil && strings.EqualFold(u.Host, pu.Host) {
			return true
		}
	}
	return false
}

func (s *Server) isSecure(r *http.Request) bool {
	if strings.HasPrefix(s.publicURL, "https://") || r.TLS != nil {
		return true
	}
	return false
}

func (s *Server) baseURL(r *http.Request) string {
	if s.publicURL != "" {
		return s.publicURL
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host, ok := sanitizeHost(r.Host)
	if !ok {
		// r.Host is attacker-controlled when the hub is exposed directly. Never
		// echo a malformed value into links or the install script.
		log.Printf("warning: ignoring malformed Host header %q", r.Host)
		host = "127.0.0.1:8787"
		if s.cfg != nil {
			if listen, ok := sanitizeHost(s.cfg.Listen); ok && usableListenHost(listen) {
				host = listen
			}
		}
	}
	return scheme + "://" + host
}

// sanitizeHost validates a Host header value: a DNS name plus optional port,
// or an IP literal (IPv6 in brackets). It returns a normalized host or false.
func sanitizeHost(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 255 {
		return "", false
	}
	var host, port string
	if strings.HasPrefix(raw, "[") {
		if h, p, err := net.SplitHostPort(raw); err == nil {
			host, port = h, p
		} else if strings.HasSuffix(raw, "]") {
			host = raw[1 : len(raw)-1]
		} else {
			return "", false
		}
	} else if h, p, err := net.SplitHostPort(raw); err == nil {
		host, port = h, p
	} else if strings.Count(raw, ":") > 1 {
		// IPv6 literals must be bracketed when used in a URL/Host header.
		return "", false
	} else {
		host = raw
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", false
		}
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return "", false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		if ip.Is6() && port == "" {
			host = "[" + ip.String() + "]"
		} else {
			host = ip.String()
		}
	} else if !validDNSName(host) {
		return "", false
	}
	if port != "" {
		host = net.JoinHostPort(host, port)
	}
	return host, true
}

func validDNSName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" || len(label) > 63 {
			return false
		}
		for i := 0; i < len(label); i++ {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
			if c == '-' && (i == 0 || i == len(label)-1) {
				return false
			}
		}
	}
	return true
}

func usableListenHost(host string) bool {
	h := host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		h = parsed
	}
	h = strings.Trim(h, "[]")
	if h == "" {
		return false
	}
	if ip, err := netip.ParseAddr(h); err == nil {
		return !ip.IsUnspecified()
	}
	return true
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	lang := s.requestLang(r)
	ip := s.clientIP(r)
	if !s.limiter.allow(ip) {
		w.Header().Set("Retry-After", strconv.Itoa(int(loginWindow.Seconds())))
		writeError(w, http.StatusTooManyRequests, i18n.T(lang, "hub.err.too_many_attempts"))
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Password == "" {
		writeError(w, http.StatusBadRequest, i18n.T(lang, "hub.err.password_required"))
		return
	}
	// Argon2id is memory-hard (64 MiB per verification). Cap concurrent
	// verifications so unauthenticated requests cannot exhaust hub memory;
	// rejected requests get 503 rather than queueing without a bound.
	select {
	case s.loginSem <- struct{}{}:
		defer func() { <-s.loginSem }()
	default:
		w.Header().Set("Retry-After", "1")
		writeError(w, http.StatusServiceUnavailable, i18n.T(lang, "hub.err.server_busy"))
		return
	}
	if !auth.VerifyPassword(s.cfg.AdminHash, body.Password) {
		s.limiter.fail(ip)
		writeError(w, http.StatusUnauthorized, i18n.T(lang, "hub.err.wrong_password"))
		return
	}
	s.limiter.succeed(ip)
	value := auth.SignSession(s.cookieSecret, "admin", 30*24*time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", HttpOnly: true,
		Secure: s.isSecure(r), SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	// Match the login cookie's attributes so browsers replace it reliably.
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		Secure: s.isSecure(r), SameSite: http.SameSiteLaxMode, MaxAge: -1,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": "admin", "version": protocol.Version})
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": protocol.Version, "push_public_key": s.cfg.VAPIDPublicKey,
		"public_url": s.baseURL(r),
	})
}

func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 2<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

// parseTrustedProxies accepts IPs and CIDRs. Proxy headers are only honored
// when the direct peer matches one of these entries.
func parseTrustedProxies(raw []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if prefix, err := netip.ParsePrefix(item); err == nil {
			out = append(out, prefix.Masked())
			continue
		}
		addr, err := netip.ParseAddr(item)
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy %q (want an IP or CIDR)", item)
		}
		addr = addr.Unmap()
		bits := 128
		if addr.Is4() {
			bits = 32
		}
		out = append(out, netip.PrefixFrom(addr, bits))
	}
	return out, nil
}

func (s *Server) isTrustedProxy(addr netip.Addr) bool {
	addr = addr.Unmap()
	for _, prefix := range s.trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// clientIP returns the address used for login rate limiting. X-Forwarded-For is
// consulted only when the direct peer is a configured trusted proxy. Walking
// right-to-left skips trusted proxies, so a client cannot prepend a fake
// address to the header and escape its own rate limit.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = strings.Trim(r.RemoteAddr, "[]")
	}
	remote, err := netip.ParseAddr(host)
	if err != nil || !s.isTrustedProxy(remote) {
		return host
	}

	var hops []string
	for _, value := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(value, ",") {
			if part = strings.TrimSpace(part); part != "" {
				hops = append(hops, part)
			}
		}
	}
	client := remote
	for i := len(hops) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(hops[i])
		if err != nil {
			// Do not trust anything left of a malformed hop; use it as an
			// opaque limiter key (bounded to avoid unbounded map keys).
			if len(hops[i]) > 64 {
				return hops[i][:64]
			}
			return hops[i]
		}
		addr = addr.Unmap()
		if s.isTrustedProxy(addr) {
			client = addr
			continue
		}
		return addr.String()
	}
	return client.String()
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
	now     func() time.Time
	max     int
	window  time.Duration
}

type limitEntry struct {
	count int
	reset time.Time
}

func newLoginLimiter() *loginLimiter {
	return newFailureLimiter(loginMaxFailures, loginWindow)
}

func newFailureLimiter(max int, window time.Duration) *loginLimiter {
	return &loginLimiter{
		entries: map[string]*limitEntry{}, now: time.Now,
		max: max, window: window,
	}
}

// allow reports whether another attempt may run. It deliberately does not
// consume an attempt: only failed password checks are recorded.
func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	e := l.entries[ip]
	return e == nil || e.count < l.max
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.pruneLocked(now)
	e := l.entries[ip]
	if e == nil {
		l.entries[ip] = &limitEntry{count: 1, reset: now.Add(l.window)}
		return
	}
	e.count++
}

func (l *loginLimiter) succeed(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, ip)
	l.pruneLocked(l.now())
}

func (l *loginLimiter) pruneLocked(now time.Time) {
	for ip, e := range l.entries {
		if !now.Before(e.reset) {
			delete(l.entries, ip)
		}
	}
}

func (s *Server) staticHandler() http.Handler {
	fsys := web.FS()
	fileServer := http.FileServer(http.FS(fsys))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/ws/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		} else if r.URL.Path == "/manifest.webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
		} else if r.URL.Path == "/sw.js" {
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Service-Worker-Allowed", "/")
		} else if strings.HasPrefix(r.URL.Path, "/app.") {
			// The bundle URL is versioned per build (?v=hash); never let a
			// stale copy of app.js survive a hub upgrade.
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})
}
