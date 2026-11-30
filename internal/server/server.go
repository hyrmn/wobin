// Package server wires the Wo Bin web application together: configuration,
// SQLite storage, sessions, CSRF, templates, pages, and the JSON API.
package server

import (
	"crypto/rand"
	"fmt"
	"io/fs"
	"net/http"

	"github.com/alexedwards/scs/sqlite3store"
	"github.com/alexedwards/scs/v2"
	"github.com/gorilla/csrf"

	"wobin/internal/server/store"
	"wobin/internal/server/web"
)

// Server holds the runtime dependencies of the application.
type Server struct {
	cfg     Config
	store   *store.Store
	session *scs.SessionManager
	csrf    func(http.Handler) http.Handler
	tpls    pageTemplates
	assets  fs.FS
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

	session := scs.New()
	session.Store = sqlite3store.New(st.DB())
	session.Lifetime = cfg.SessionLifetime
	session.Cookie.Name = "wobin_session"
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
			http.Error(w, "invalid CSRF token", http.StatusForbidden)
		})),
	)

	return &Server{
		cfg:     cfg,
		store:   st,
		session: session,
		csrf:    csrfMW,
		tpls:    tpls,
		assets:  assets,
	}, nil
}

// Close releases the database.
func (s *Server) Close() error { return s.store.Close() }

// Handler builds the full HTTP handler: routes wrapped in recovery,
// logging, sessions, and CSRF middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok"))
	})
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", http.FileServerFS(s.assets)))

	// Unauthenticated pages.
	mux.HandleFunc("GET /login", s.pageLogin)
	mux.HandleFunc("POST /login", s.notImplementedPOST)
	mux.HandleFunc("GET /register", s.pageRegister)
	mux.HandleFunc("POST /register", s.notImplementedPOST)
	mux.HandleFunc("POST /logout", s.notImplementedPOST)

	// Authenticated pages.
	mux.HandleFunc("GET /{$}", s.requireUser(s.pageCalendar))
	mux.HandleFunc("POST /days", s.requireUser(s.notImplementedPOST)) // htmx: set/clear a day
	mux.HandleFunc("GET /bulk", s.requireUser(s.pageBulk))
	mux.HandleFunc("POST /bulk/ranges", s.requireUser(s.notImplementedPOST))
	mux.HandleFunc("POST /bulk/csv", s.requireUser(s.notImplementedPOST))
	mux.HandleFunc("GET /bulk/template.csv", s.requireUser(s.serveTemplateCSV))
	mux.HandleFunc("GET /settings", s.requireUser(s.pageSettings))
	mux.HandleFunc("POST /settings/tokens", s.requireUser(s.notImplementedPOST))
	mux.HandleFunc("POST /settings/tokens/revoke", s.requireUser(s.notImplementedPOST))
	mux.HandleFunc("GET /report", s.requireUser(s.pageReport))
	mux.HandleFunc("GET /report.csv", s.requireUser(s.notImplementedGET))

	// JSON API (Bearer PAT auth arrives in Wave 2; stubs for now).
	mux.HandleFunc("GET /api/v1/me", s.apiStub)
	mux.HandleFunc("PUT /api/v1/days/{date}", s.apiStub)
	mux.HandleFunc("DELETE /api/v1/days/{date}", s.apiStub)
	mux.HandleFunc("GET /api/v1/days", s.apiStub)
	mux.HandleFunc("POST /api/v1/days/bulk", s.apiStub)

	return s.recoverMiddleware(s.logMiddleware(s.session.LoadAndSave(s.csrf(mux))))
}
