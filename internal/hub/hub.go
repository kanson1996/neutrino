package hub

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/acme/autocert"

	"github.com/kanson1996/neutrino/internal/auth"
	"github.com/kanson1996/neutrino/internal/config"
	"github.com/kanson1996/neutrino/internal/protocol"
	"github.com/kanson1996/neutrino/internal/store"
	"github.com/kanson1996/neutrino/internal/web"
)

const sessionCookie = "neu_session"

type Server struct {
	cfg          *config.HubConfig
	st           *store.Store
	reg          *Registry
	push         *Pusher
	cookieSecret []byte
	publicURL    string
	limiter      *loginLimiter
	streams      *streamRegistry
	jobs         *reportJobs
	updates      *updateState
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
	s := &Server{
		cfg:          cfg,
		st:           st,
		reg:          NewRegistry(),
		cookieSecret: []byte(cfg.CookieSecret),
		publicURL:    strings.TrimRight(cfg.PublicURL, "/"),
		limiter:      newLoginLimiter(),
		streams:      newStreamRegistry(),
		jobs:         newReportJobs(),
		updates:      newUpdateState(),
	}
	s.push = NewPusher(cfg, st)
	s.reg.SetHandlers(s.handleNodeEvent, s.handleNodeTerminal, s.handleNodeHello)
	s.reg.SetOffline(s.streams.closeNode)
	return s, nil
}

func (s *Server) Close() error { return s.st.Close() }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": protocol.Version, "commit": protocol.Commit})
	})
	mux.HandleFunc("POST /api/login", s.handleLogin)
	mux.HandleFunc("POST /api/logout", s.auth(s.handleLogout))
	mux.HandleFunc("GET /api/me", s.auth(s.handleMe))
	mux.HandleFunc("GET /api/config", s.auth(s.handleConfig))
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

func (s *Server) Run(ctx context.Context) error {
	handler := s.Handler()
	go s.updateLoop(ctx)
	if s.cfg.Domain == "" {
		srv := &http.Server{Addr: s.cfg.Listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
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
	httpSrv := &http.Server{
		Addr: ":80",
		Handler: m.HTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://"+r.Host+r.URL.String(), http.StatusPermanentRedirect)
		})),
	}
	httpsSrv := &http.Server{
		Addr:      ":443",
		Handler:   handler,
		TLSConfig: &tls.Config{GetCertificate: m.GetCertificate, MinVersion: tls.VersionTLS12},
	}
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
		if _, ok := s.currentUser(r); !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !s.sameOrigin(r) {
			writeError(w, http.StatusForbidden, "origin not allowed")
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
	if err != nil {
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
	host := u.Hostname()
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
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
	return scheme + "://" + r.Host
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := remoteIP(r)
	if !s.limiter.allow(ip) {
		writeError(w, http.StatusTooManyRequests, "too many attempts; try again later")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Password == "" {
		writeError(w, http.StatusBadRequest, "password is required")
		return
	}
	if !auth.VerifyPassword(s.cfg.AdminHash, body.Password) {
		writeError(w, http.StatusUnauthorized, "wrong password")
		return
	}
	value := auth.SignSession(s.cookieSecret, "admin", 30*24*time.Hour)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", HttpOnly: true,
		Secure: s.isSecure(r), SameSite: http.SameSiteLaxMode, MaxAge: 30 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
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

func remoteIP(r *http.Request) string {
	if host, _, ok := strings.Cut(r.RemoteAddr, ":"); ok {
		return host
	}
	return r.RemoteAddr
}

type loginLimiter struct {
	mu      sync.Mutex
	entries map[string]*limitEntry
}

type limitEntry struct {
	count int
	reset time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{entries: map[string]*limitEntry{}}
}

func (l *loginLimiter) allow(ip string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	e := l.entries[ip]
	if e == nil || now.After(e.reset) {
		l.entries[ip] = &limitEntry{count: 1, reset: now.Add(5 * time.Minute)}
		return true
	}
	e.count++
	return e.count <= 10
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
