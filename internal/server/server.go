// Package server wires the Wo Bin web application together: configuration,
// SQLite storage, sessions, CSRF, templates, pages, and the JSON API.
package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"time"

	"github.com/alexedwards/scs/sqlite3store"
	"github.com/alexedwards/scs/v2"
	"github.com/gorilla/csrf"

	"wobin/internal/server/store"
	"wobin/internal/server/web"
)

// Server holds the runtime dependencies of the application.
type Server struct {
	cfg      Config
	store    *store.Store
	session  *scs.SessionManager
	csrf     func(http.Handler) http.Handler
	tpls     pageTemplates
	assets   fs.FS
	throttle *loginThrottle
}

// New builds a Server from cfg, opening the database and applying
// migrations as part of startup.
func New(cfg Config) (*Server, error) {
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}

	assets, err := fs.Sub(web.FS, "assets")
	if err != nil {
		return nil, fmt.Errorf("assets subtree: %w", err)
	}

	tpls, err := loadTemplates()
	if err != nil {
		return nil, err
	}

	if cfg.DevAuthBypass {
		if cfg.CookieSecure {
			return nil, fmt.Errorf("refusing to start: WOBIN_DEV_AUTH_BYPASS together with secure cookies makes the dev bypass unreachable; disable WOBIN_COOKIE_SECURE for local dev")
		}
		slog.Warn("DEV AUTH BYPASS ENABLED — every request is authenticated as a fake user; never run this in production")
		// The bypass fabricates user ID 1; make sure the row exists so day
		// writes don't violate the days.user_id foreign key. If ID 1 is
		// already a REAL account, refuse to start — otherwise every bypass
		// request would operate as that user.
		if err := st.EnsureDevUser(context.Background()); err != nil {
			return nil, fmt.Errorf("ensure dev user: %w", err)
		}
		if u, err := st.UserByID(context.Background(), 1); err != nil {
			return nil, fmt.Errorf("dev user check: %w", err)
		} else if u != nil && u.Email != "dev@wobin.local" {
			return nil, fmt.Errorf("refusing to start: WOBIN_DEV_AUTH_BYPASS would impersonate the real user ID 1 (%s)", u.Email)
		}
	}
	if cfg.Location == nil {
		cfg.Location = time.UTC
	}

	session := scs.New()
	session.Store = sqlite3store.New(st.DB())
	session.Lifetime = cfg.SessionLifetime
	session.HashTokenInStore = true // store a hash of the token, not the token itself
	session.Cookie.Name = "wobin_session"
	session.Cookie.Path = "/" // without an explicit path some clients drop it
	session.Cookie.HttpOnly = true
	session.Cookie.SameSite = http.SameSiteLaxMode
	session.Cookie.Secure = cfg.CookieSecure

	// CSRF keys are generated per boot (see docs/followup.md).
	csrfKey := make([]byte, 32)
	if _, err := rand.Read(csrfKey); err != nil {
		return nil, fmt.Errorf("csrf key: %w", err)
	}
	csrfMW := csrf.Protect(csrfKey,
		csrf.Secure(cfg.CookieSecure),
		csrf.CookieName("wobin_csrf"),
		csrf.Path("/"),
		csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Log the package's failure reason server-side for debugging;
			// clients only get a generic 403 (the reason leaks internals).
			slog.Warn("csrf rejected", "reason", csrf.FailureReason(r).Error(), "path", r.URL.Path)
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
		})),
	)

	return &Server{
		cfg:      cfg,
		store:    st,
		session:  session,
		csrf:     csrfMW,
		tpls:     tpls,
		assets:   assets,
		throttle: newLoginThrottle(),
	}, nil
}

// Close releases the database.
func (s *Server) Close() error { return s.store.Close() }

// plaintextHTTP marks non-TLS requests as plaintext for gorilla/csrf ONLY
// when cookies are not Secure (dev / plain-HTTP local use). In production
// (CookieSecure=true behind TLS) the strict HTTPS Referer check stays on.
func (s *Server) plaintextHTTP(next http.Handler) http.Handler {
	if s.cfg.CookieSecure {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil {
			r = csrf.PlaintextHTTPRequest(r)
		}
		next.ServeHTTP(w, r)
	})
}

// Handler builds the full HTTP handler: routes wrapped in recovery,
// logging, and sessions. HTML routes additionally get CSRF protection;
// /api/v1 uses Bearer PAT auth instead (no cookies, no CSRF).
func (s *Server) Handler() http.Handler {
	pages := http.NewServeMux()

	pages.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	pages.Handle("GET /assets/", http.StripPrefix("/assets/",
		http.FileServerFS(noIndexFS{s.assets})))

	// Unauthenticated pages.
	pages.HandleFunc("GET /login", s.pageLogin)
	pages.HandleFunc("POST /login", s.postLogin)
	pages.HandleFunc("GET /register", s.pageRegister)
	pages.HandleFunc("POST /register", s.postRegister)
	pages.HandleFunc("POST /logout", s.postLogout)

	// Authenticated pages.
	pages.HandleFunc("GET /{$}", s.requireUser(s.pageCalendar))
	pages.HandleFunc("POST /days", s.requireUser(s.postDays)) // htmx: set/clear a day
	pages.HandleFunc("GET /bulk", s.requireUser(s.pageBulk))
	pages.HandleFunc("POST /bulk/ranges", s.requireUser(s.postBulkRanges))
	pages.HandleFunc("POST /bulk/csv", s.requireUser(s.postBulkCSV))
	pages.HandleFunc("GET /bulk/template.csv", s.requireUser(s.serveTemplateCSV))
	pages.HandleFunc("GET /settings", s.requireUser(s.pageSettings))
	pages.HandleFunc("POST /settings/tokens", s.requireUser(s.postTokenCreate))
	pages.HandleFunc("POST /settings/tokens/revoke", s.requireUser(s.postTokenRevoke))
	pages.HandleFunc("GET /report", s.requireUser(s.pageReport))
	pages.HandleFunc("GET /report.csv", s.requireUser(s.reportCSV))

	// JSON API (Bearer PAT auth; deliberately outside the CSRF wrapper —
	// token auth, not cookies).
	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/me", s.requirePAT(s.apiMe))
	api.HandleFunc("PUT /api/v1/days/{date}", s.requirePAT(s.apiPutDay))
	api.HandleFunc("DELETE /api/v1/days/{date}", s.requirePAT(s.apiDeleteDay))
	api.HandleFunc("GET /api/v1/days", s.requirePAT(s.apiListDays))
	api.HandleFunc("POST /api/v1/days/bulk", s.requirePAT(s.apiBulk))

	root := http.NewServeMux()
	// logMiddleware wraps recoverMiddleware so a recovered panic still emits
	// its request line (an outer recover would unwind past the logger).
	root.Handle("/api/", s.logMiddleware(s.recoverMiddleware(s.session.LoadAndSave(s.jsonErrors(api)))))
	root.Handle("/", s.logMiddleware(s.recoverMiddleware(s.session.LoadAndSave(s.plaintextHTTP(s.csrf(pages))))))
	return root
}

// jsonErrors converts the API mux's plain-text 404/405 responses (Go's
// ServeMux defaults) into the JSON error envelope every /api/v1 response
// must use (docs/api.md). API payloads are small and capped, so buffering
// the response is cheap.
func (s *Server) jsonErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		rec := &statusRecorder{header: make(http.Header), body: &buf}
		next.ServeHTTP(rec, r)
		if rec.code == http.StatusNotFound || rec.code == http.StatusMethodNotAllowed {
			writeAPIError(w, rec.code, "not_found", "unknown route or method")
			return
		}
		for k, vv := range rec.header {
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(rec.code)
		_, _ = buf.WriteTo(w)
	})
}

// statusRecorder buffers a response so a wrapper can rewrite it.
type statusRecorder struct {
	header http.Header
	body   *bytes.Buffer
	code   int
}

func (r *statusRecorder) Header() http.Header { return r.header }
func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.code == 0 {
		r.code = http.StatusOK
	}
	return r.body.Write(b)
}
func (r *statusRecorder) WriteHeader(code int) {
	if r.code == 0 {
		r.code = code
	}
}

// noIndexFS hides directory listings: requesting a directory path (no file)
// 404s instead of listing the embedded assets.
type noIndexFS struct{ fs fs.FS }

func (n noIndexFS) Open(name string) (fs.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err == nil && fi.IsDir() {
		f.Close()
		return nil, fs.ErrNotExist
	}
	return f, nil
}
