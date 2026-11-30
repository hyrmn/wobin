package server

import (
	"html"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"wobin/internal/server/store"
)

// ---------------------------------------------------------------------------
// Shared test harness

// testServer wraps an httptest.Server around a real Server with a temp-file
// SQLite database.
type testServer struct {
	*Server
	TS  *httptest.Server
	URL string
}

func newTestServerWithConfig(t *testing.T, cfg Config) *testServer {
	t.Helper()
	cfg.DBPath = filepath.Join(t.TempDir(), "wobin.db")
	cfg.CookieSecure = false // httptest speaks plain HTTP
	if cfg.Location == nil {
		cfg.Location = time.UTC
	}
	if cfg.SessionLifetime == 0 {
		cfg.SessionLifetime = time.Hour
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	t.Cleanup(func() {
		srv.Close()
	})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return &testServer{Server: srv, TS: ts, URL: ts.URL}
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	return newTestServerWithConfig(t, Config{RegistrationOpen: true})
}

// client returns an HTTP client with a cookie jar that does NOT follow
// redirects, so tests can assert on 303s.
func (ts *testServer) client() *http.Client {
	jar, err := cookiejar.New(nil)
	if err != nil {
		tFatal(err)
	}
	return &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func tFatal(err error) {
	panic(err) // only reachable if cookiejar.New fails, which is impossible
}

// mustGet performs a GET via c, failing the test on transport errors.
func (ts *testServer) mustGet(t *testing.T, c *http.Client, path string) *http.Response {
	t.Helper()
	res, err := c.Get(ts.URL + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return res
}

// csrf fetches a usable CSRF token by scraping the masked token that
// base.html renders into <meta name="csrf-token"> (gorilla/csrf v1.7 stores
// an encoded cookie + per-request mask, so the cookie value itself is not
// postable).
func (ts *testServer) csrf(t *testing.T, c *http.Client) string {
	t.Helper()
	res := ts.mustGet(t, c, "/login")
	page := body(t, res)
	m := csrfMetaRe.FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no csrf-token meta tag on login page")
	}
	// html/template escapes the base64 token inside the attribute context.
	return html.UnescapeString(m[1])
}

var csrfMetaRe = regexp.MustCompile(`<meta name="csrf-token" content="([^"]+)"`)

// postForm sends a form POST with the CSRF token filled in.
func (ts *testServer) postForm(t *testing.T, c *http.Client, path string, vals url.Values) *http.Response {
	vals.Set("gorilla.csrf.Token", ts.csrf(t, c))
	res, err := c.PostForm(ts.URL+path, vals)
	if err != nil {
		panic(err)
	}
	return res
}

func body(t *testing.T, res *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(b)
}

func mustStatus(t *testing.T, res *http.Response, want int, context string) {
	t.Helper()
	if res.StatusCode != want {
		t.Fatalf("%s: status = %d, want %d; body: %s", context, res.StatusCode, want, firstLine(body(t, res)))
	}
}

// registerAndLogin creates an account via the real register flow and leaves
// the client logged in (returns the generated test user's email).
func (ts *testServer) registerAndLogin(t *testing.T, c *http.Client) string {
	t.Helper()
	email := "ben@example.com"
	res := ts.postForm(t, c, "/register", url.Values{
		"name":     {"Ben"},
		"email":    {email},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusSeeOther, "register")
	res = ts.mustGet(t, c, "/") // follow the redirect target
	mustStatus(t, res, http.StatusOK, "calendar after register")
	return email
}

// apiUser creates a user + PAT directly in the store (bypassing the HTML
// flow, which web_test.go covers) and returns the raw token secret.
func (ts *testServer) apiUser(t *testing.T, email string) (secret string, u *store.User) {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte("secretpassword"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	u, err = ts.store.CreateUser(t.Context(), email, "Test User", string(hash))
	if err != nil {
		t.Fatal(err)
	}
	secret, err = newTokenSecret()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.store.CreateToken(t.Context(), u.ID, "test", hashToken(secret)); err != nil {
		t.Fatal(err)
	}
	return secret, u
}

// apiCall performs an authenticated JSON API request.
func (ts *testServer) apiCall(t *testing.T, method, path, token, contentType, body string) *http.Response {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, ts.URL+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// ---------------------------------------------------------------------------
// Auth flow tests

func TestRegisterLoginFlow(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()

	email := ts.registerAndLogin(t, c)

	// The session cookie holds the user: the calendar renders for them.
	res := ts.mustGet(t, c, "/")
	mustStatus(t, res, http.StatusOK, "GET /")
	page := body(t, res)
	if !strings.Contains(page, `data-date="`) {
		t.Fatal("logged-in calendar page has no day cells")
	}

	// Logout ends the session.
	res = ts.postForm(t, c, "/logout", url.Values{})
	mustStatus(t, res, http.StatusSeeOther, "logout")
	res = ts.mustGet(t, c, "/")
	mustStatus(t, res, http.StatusSeeOther, "GET / after logout")
	if loc := res.Header.Get("Location"); loc != "/login" {
		t.Fatalf("redirect after logout = %q, want /login", loc)
	}

	// Login works with the registered (lowercased) email.
	res = ts.postForm(t, c, "/login", url.Values{
		"email":    {strings.ToUpper(email)}, // normalization: case-insensitive
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusSeeOther, "login")
}

func TestLoginWrongPassword(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	// Fresh client = logged out.
	c2 := ts.client()
	res := ts.postForm(t, c2, "/login", url.Values{
		"email":    {"ben@example.com"},
		"password": {"wrongwrongwrong"},
	})
	mustStatus(t, res, http.StatusOK, "login wrong password")
	if b := body(t, res); !strings.Contains(b, "incorrect") {
		t.Fatalf("login page should show an error, got: %q", firstLine(b))
	}
}

func TestLoginThrottleLockout(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	c2 := ts.client()
	for i := 0; i < throttleMaxFails; i++ {
		res := ts.postForm(t, c2, "/login", url.Values{
			"email":    {"ben@example.com"},
			"password": {"wrongwrongwrong"},
		})
		mustStatus(t, res, http.StatusOK, "failed login")
	}

	// The account is now locked: even the CORRECT password is refused.
	res := ts.postForm(t, c2, "/login", url.Values{
		"email":    {"ben@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusOK, "login while locked")
	if b := body(t, res); !strings.Contains(b, "Too many") {
		t.Fatalf("expected lockout message, got: %q", firstLine(b))
	}

	// A different account from the same IP is unaffected.
	c3 := ts.client()
	res = ts.postForm(t, c3, "/register", url.Values{
		"name":     {"Zoe"},
		"email":    {"zoe@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusSeeOther, "other account register")
}

func TestRegisterDuplicateEmail(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	c2 := ts.client()
	res := ts.postForm(t, c2, "/register", url.Values{
		"name":     {"Ben Again"},
		"email":    {"BEN@example.com"}, // case-insensitive duplicate
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusOK, "duplicate register")
	if b := body(t, res); !strings.Contains(b, "already registered") {
		t.Fatalf("expected duplicate-email error, got: %q", firstLine(b))
	}
}

func TestRegistrationClosed(t *testing.T) {
	ts := newTestServerWithConfig(t, Config{RegistrationOpen: false})
	c := ts.client()

	res := ts.mustGet(t, c, "/register")
	mustStatus(t, res, http.StatusNotFound, "GET /register closed")
	res = ts.postForm(t, c, "/register", url.Values{
		"email":    {"x@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusNotFound, "POST /register closed")
}

func TestRegistrationDefaultsClosed(t *testing.T) {
	t.Setenv("WOBIN_REGISTRATION", "")
	if cfg := ConfigFromEnv(); cfg.RegistrationOpen {
		t.Fatal("WOBIN_REGISTRATION must default to closed")
	}
	t.Setenv("WOBIN_REGISTRATION", "true")
	if cfg := ConfigFromEnv(); !cfg.RegistrationOpen {
		t.Fatal("WOBIN_REGISTRATION=true must open registration")
	}
}

func TestDevBypassRefusesSecureCookies(t *testing.T) {
	cfg := Config{
		DBPath:          filepath.Join(t.TempDir(), "wobin.db"),
		DevAuthBypass:   true,
		CookieSecure:    true,
		SessionLifetime: time.Hour,
		Location:        time.UTC,
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("server must refuse to start with dev bypass + secure cookies")
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	return s
}
