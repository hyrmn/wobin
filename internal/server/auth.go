package server

import (
	"context"
	"encoding/gob"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"wobin/internal/server/store"
)

type ctxKey int

const userCtxKey ctxKey = 0

// scs persists session values (map[string]any) via gob, which requires the
// concrete type to be registered once. The pointer type is registered so a
// decoded session yields *store.User (what currentUser asserts).
func init() {
	gob.Register(&store.User{})
}

// currentUser returns the authenticated user for the request, if any.
//
// The session stores the logged-in *store.User under "user" (set at login).
// WOBIN_DEV_AUTH_BYPASS=true short-circuits every request as a fake user — a
// development-only path that must never be enabled in production.
func (s *Server) currentUser(r *http.Request) *store.User {
	if s.cfg.DevAuthBypass {
		return &store.User{ID: 1, Email: "dev@wobin.local", Name: "Dev"}
	}
	if u, ok := s.session.Get(r.Context(), "user").(*store.User); ok {
		return u
	}
	return nil
}

// userFrom reads the user set by requireUser/requirePAT out of the request
// context.
func userFrom(r *http.Request) *store.User {
	u, _ := r.Context().Value(userCtxKey).(*store.User)
	return u
}

// withUser returns a context carrying the authenticated user.
func withUser(r *http.Request, u *store.User) context.Context {
	return context.WithValue(r.Context(), userCtxKey, u)
}

// requireUser guards page routes: unauthenticated requests are redirected
// to /login.
func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u := s.currentUser(r); u != nil {
			next(w, r.WithContext(context.WithValue(r.Context(), userCtxKey, u)))
			return
		}
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}

// ---------------------------------------------------------------------------
// Login throttling (in-memory, per IP+email)

const (
	throttleMaxFails = 5                // failures before lockout
	throttleLockout  = 10 * time.Minute // lockout duration
)

type throttleState struct {
	fails    int
	lastFail time.Time
	lockedTo time.Time
}

type loginThrottle struct {
	mu     sync.Mutex
	states map[string]*throttleState
}

// dummyPasswordHash is compared against on the missing-user login path to
// equalize response timing (user enumeration defense).
var dummyPasswordHash = func() []byte {
	h, err := bcrypt.GenerateFromPassword([]byte("wobin-dummy-password"), bcrypt.DefaultCost)
	if err != nil {
		panic(err) // static input; cannot fail in practice
	}
	return h
}()

func newLoginThrottle() *loginThrottle {
	return &loginThrottle{states: map[string]*throttleState{}}
}

// throttleKey builds the per-IP+email lockout key. X-Forwarded-For is only
// honored when TrustProxy is on (the server sits behind a proxy that APPENDS
// the real peer IP, e.g. Caddy); otherwise a client could spoof the header
// and dodge the lockout entirely by rotating it per attempt.
func (s *Server) throttleKey(r *http.Request, email string) string {
	ip := r.RemoteAddr
	if host, _, err := net.SplitHostPort(ip); err == nil {
		ip = host // ignore the per-connection source port
	}
	if s.cfg.TrustProxy {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			// Only the LAST entry is appended by the trusted proxy;
			// earlier entries are client-controlled.
			parts := strings.Split(fwd, ",")
			if last := strings.TrimSpace(parts[len(parts)-1]); last != "" {
				ip = last
			}
		}
	}
	return ip + "|" + strings.ToLower(strings.TrimSpace(email))
}

// locked reports whether the key is currently locked out.
func (t *loginThrottle) locked(key string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked()
	st, ok := t.states[key]
	return ok && time.Now().Before(st.lockedTo)
}

// pruneLocked evicts expired states so spoofed keys cannot grow the map
// without bound. Callers must hold t.mu.
func (t *loginThrottle) pruneLocked() {
	if len(t.states) < 512 {
		return
	}
	now := time.Now()
	for k, st := range t.states {
		if now.After(st.lockedTo) && now.Sub(st.lastFail) > throttleLockout {
			delete(t.states, k)
		}
	}
}

// fail records a failed attempt, possibly locking the key.
func (t *loginThrottle) fail(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	st, ok := t.states[key]
	if !ok || time.Since(st.lastFail) > throttleLockout {
		st = &throttleState{}
		t.states[key] = st
	}
	st.fails++
	st.lastFail = time.Now()
	if st.fails >= throttleMaxFails {
		st.lockedTo = time.Now().Add(throttleLockout)
		st.fails = 0
	}
}

// reset forgets failures after a successful login.
func (t *loginThrottle) reset(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.states, key)
}

// ---------------------------------------------------------------------------
// Auth handlers

func (s *Server) loginUser(w http.ResponseWriter, r *http.Request, u *store.User) {
	// Rotate the session token on privilege change (fixation defense).
	s.session.RenewToken(r.Context())
	s.session.Put(r.Context(), "user", u)
}

func (s *Server) postLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")

	key := s.throttleKey(r, email)
	if s.throttle.locked(key) {
		s.renderLoginError(w, r, "Too many failed attempts. Try again in a few minutes.")
		return
	}

	u, err := s.store.UserByEmail(r.Context(), email)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if u == nil {
		// Burn comparable time on the missing-user path so unknown emails
		// are not distinguishable by response timing.
		_ = bcrypt.CompareHashAndPassword(dummyPasswordHash, []byte(password))
		s.throttle.fail(key)
		s.renderLoginError(w, r, "Email or password is incorrect.")
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		s.throttle.fail(key)
		s.renderLoginError(w, r, "Email or password is incorrect.")
		return
	}
	s.throttle.reset(key)
	s.loginUser(w, r, u)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// loginData is the login page's template data: Error when a login attempt
// failed, RegistrationOpen gates the "Create one" link.
type loginData struct {
	Error            string
	RegistrationOpen bool
}

func (s *Server) renderLoginError(w http.ResponseWriter, r *http.Request, msg string) {
	s.render(w, r, "login", loginData{Error: msg, RegistrationOpen: s.cfg.RegistrationOpen})
}

func (s *Server) postRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	email := strings.TrimSpace(r.PostFormValue("email"))
	password := r.PostFormValue("password")

	if email == "" || !strings.Contains(email, "@") {
		s.renderRegisterError(w, r, "Please enter a valid email address.")
		return
	}
	if len(password) < 8 {
		s.renderRegisterError(w, r, "Password must be at least 8 characters.")
		return
	}
	if len(password) > 72 {
		// bcrypt rejects passwords over 72 bytes with an error that would
		// surface as a 500; give the user a validation message instead.
		s.renderRegisterError(w, r, "Password must be at most 72 characters.")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	u, err := s.store.CreateUser(r.Context(), email, name, string(hash))
	if err == store.ErrDuplicateEmail {
		s.renderRegisterError(w, r, "That email is already registered.")
		return
	}
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	s.loginUser(w, r, u)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) renderRegisterError(w http.ResponseWriter, r *http.Request, msg string) {
	s.render(w, r, "register", struct{ Error string }{msg})
}

func (s *Server) postLogout(w http.ResponseWriter, r *http.Request) {
	if err := s.session.Destroy(r.Context()); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
