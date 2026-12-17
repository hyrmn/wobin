package server

// Audit hardening tests: each test here kills a mutation that survived the
// pre-audit suite (code review, mutation testing) or covers a bug fixed
// during the audit (CSV parser, timezone, password cap, JSON error envelope,
// trust-proxy throttle, upload caps, register-link gating).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"wobin/internal/client"
)

// TestDevBypassTokenCreationForbidden: under the dev auth bypass the fake
// session must never mint persistent credentials (web.go guard).
func TestDevBypassTokenCreationForbidden(t *testing.T) {
	ts := newTestServerWithConfig(t, Config{DevAuthBypass: true})
	c := ts.client()

	res := ts.postForm(t, c, "/settings/tokens", url.Values{"name": {"sneaky"}})
	mustStatus(t, res, http.StatusForbidden, "token creation under dev bypass")

	tokens, err := ts.store.ListTokens(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(tokens) != 0 {
		t.Fatalf("dev bypass minted %d tokens", len(tokens))
	}
}

// TestRevokeTokenIsUserScoped: revoking must only ever delete the caller's
// own token rows (store query must keep "AND user_id = ?").
func TestRevokeTokenIsUserScoped(t *testing.T) {
	ts := newTestServer(t)
	secretA, uA := ts.apiUser(t, "owner@example.com")
	_, uB := ts.apiUser(t, "attacker@example.com")

	tokens, err := ts.store.ListTokens(t.Context(), uA.ID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("seed token: %v (%v)", tokens, err)
	}
	tokenA := tokens[0]

	removed, err := ts.store.RevokeToken(t.Context(), uB.ID, tokenA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if removed {
		t.Fatal("user B revoked user A's token")
	}
	// User A's token still authenticates.
	res := ts.apiCall(t, "GET", "/api/v1/me", secretA, "", "")
	mustStatus(t, res, http.StatusOK, "token A after foreign revoke attempt")
}

// TestLoginRenewsSessionToken: login must rotate the session cookie
// (session-fixation defense); removing RenewToken must fail this test.
func TestLoginRenewsSessionToken(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()

	ts.registerAndLogin(t, c)
	before := sessionCookie(t, c, ts.URL)

	res := ts.postForm(t, c, "/logout", url.Values{})
	mustStatus(t, res, http.StatusSeeOther, "logout")
	res = ts.postForm(t, c, "/login", url.Values{
		"email":    {"ben@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusSeeOther, "login")

	after := sessionCookie(t, c, ts.URL)
	if before == "" || after == "" {
		t.Fatal("no session cookie observed")
	}
	if before == after {
		t.Fatal("session token was not renewed on login")
	}
}

func sessionCookie(t *testing.T, c *http.Client, rawURL string) string {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	for _, ck := range c.Jar.Cookies(u) {
		if ck.Name == "wobin_session" {
			return ck.Value
		}
	}
	return ""
}

// TestAPIRejectsUnknownFieldsAndTrailingContent: strict JSON decoding must
// reject unknown fields and trailing values (both guards removed together
// would still pass the old suite).
func TestAPIRejectsUnknownFieldsAndTrailingContent(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "strict@example.com")

	res := ts.apiCall(t, "PUT", "/api/v1/days/2026-11-05", secret, "application/json",
		`{"status":"home","user_id":99}`)
	mustStatus(t, res, http.StatusBadRequest, "unknown field on PUT day")

	res = ts.apiCall(t, "PUT", "/api/v1/days/2026-11-05", secret, "application/json",
		`{"status":"home"}{"x":1}`)
	mustStatus(t, res, http.StatusBadRequest, "trailing JSON on PUT day")

	res = ts.apiCall(t, "POST", "/api/v1/days/bulk", secret, "application/json",
		`{"ranges":[{"from":"2026-11-01","to":"2026-11-02","status":"home","owner":1}]}`)
	mustStatus(t, res, http.StatusBadRequest, "unknown field on bulk")
}

// TestThrottleLockoutIsPerEmail: the lockout key must include the email —
// locking one account must not lock a different account from the same IP.
func TestThrottleLockoutIsPerEmail(t *testing.T) {
	ts := newTestServer(t)
	c1 := ts.client()
	ts.registerUser(t, c1, "victim@example.com", "secretpassword")
	ts.registerUser(t, c1, "other@example.com", "secretpassword")

	// Burn the victim's allowance with wrong passwords.
	for i := 0; i < 5; i++ {
		res := ts.postForm(t, c1, "/login", url.Values{
			"email":    {"victim@example.com"},
			"password": {"wrong-password"},
		})
		mustStatus(t, res, http.StatusOK, "failed login")
	}
	res := ts.postForm(t, c1, "/login", url.Values{
		"email":    {"victim@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusOK, "locked login re-renders form")
	if page := body(t, res); !strings.Contains(page, "Too many failed attempts") {
		t.Fatalf("victim not locked out: %q", firstLine(page))
	}

	// A different account from the same IP still logs in.
	c2 := ts.client()
	res = ts.postForm(t, c2, "/login", url.Values{
		"email":    {"other@example.com"},
		"password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusSeeOther, "other account login while victim locked")
}

func (ts *testServer) registerUser(t *testing.T, c *http.Client, email, password string) {
	t.Helper()
	res := ts.postForm(t, c, "/register", url.Values{
		"name":     {"User"},
		"email":    {email},
		"password": {password},
	})
	mustStatus(t, res, http.StatusSeeOther, "register "+email)
}

// postLoginWithXFF performs a CSRF-filled login POST, optionally carrying an
// X-Forwarded-For header (the throttle's IP source under trust).
func postLoginWithXFF(t *testing.T, ts *testServer, c *http.Client, email, password, xff string) *http.Response {
	t.Helper()
	vals := url.Values{"email": {email}, "password": {password}}
	vals.Set("gorilla.csrf.Token", ts.csrf(t, c))
	req, err := http.NewRequest("POST", ts.URL+"/login", strings.NewReader(vals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestThrottleIgnoresSpoofedXFFWithoutTrustProxy: with TrustProxy off, a
// client rotating X-Forwarded-For cannot dodge the lockout.
func TestThrottleIgnoresSpoofedXFFWithoutTrustProxy(t *testing.T) {
	ts := newTestServer(t)
	ts.registerUser(t, ts.client(), "spoof@example.com", "secretpassword")

	c := ts.client()
	for i := 0; i < 5; i++ {
		res := postLoginWithXFF(t, ts, c, "spoof@example.com", "wrong",
			fmt.Sprintf("203.0.113.%d", i+1)) // fresh fake IP per attempt
		mustStatus(t, res, http.StatusOK, "failed login")
	}
	res := postLoginWithXFF(t, ts, c, "spoof@example.com", "secretpassword", "203.0.113.99")
	mustStatus(t, res, http.StatusOK, "locked re-renders form")
	if page := body(t, res); !strings.Contains(page, "Too many failed attempts") {
		t.Fatalf("spoofed XFF bypassed the lockout: %q", firstLine(page))
	}
}

// TestThrottleHonorsXFFWithTrustProxy: behind the trusted proxy the real
// client IP is used, so a different proxied client is not locked out.
func TestThrottleHonorsXFFWithTrustProxy(t *testing.T) {
	ts := newTestServerWithConfig(t, Config{RegistrationOpen: true, TrustProxy: true})
	ts.registerUser(t, ts.client(), "proxied@example.com", "secretpassword")

	c := ts.client()
	for i := 0; i < 5; i++ {
		res := postLoginWithXFF(t, ts, c, "proxied@example.com", "wrong", "203.0.113.7")
		mustStatus(t, res, http.StatusOK, "failed login")
	}
	res := postLoginWithXFF(t, ts, c, "proxied@example.com", "secretpassword", "198.51.100.42")
	mustStatus(t, res, http.StatusSeeOther, "different proxied client not locked")
}

// TestBuildMonthMondayFirst: the grid is Monday-first — November 2026
// starts on a Sunday, so the first week has 6 padding cells.
func TestBuildMonthMondayFirst(t *testing.T) {
	nov := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
	mv := buildMonth(nov, time.UTC)
	if len(mv.Weeks) == 0 || len(mv.Weeks[0]) != 7 {
		t.Fatalf("first week malformed: %+v", mv.Weeks)
	}
	for i := 0; i < 6; i++ {
		if !mv.Weeks[0][i].Outside {
			t.Fatalf("cell %d should be padding for a Sunday-start month", i)
		}
	}
	if got := mv.Weeks[0][6].Date; got != "2026-11-01" {
		t.Fatalf("first real cell = %q, want 2026-11-01 (Monday-first)", got)
	}
}

// TestMonthParamIsLocationAnchored: a west-of-UTC zone must not shift the
// requested month back a day (UTC-midnight parse + .In(loc) did exactly that).
func TestMonthParamIsLocationAnchored(t *testing.T) {
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip("tzdata unavailable")
	}
	ts := newTestServerWithConfig(t, Config{RegistrationOpen: true, Location: loc})
	c := ts.client()
	ts.registerAndLogin(t, c)

	res := ts.mustGet(t, c, "/?month=2026-11")
	mustStatus(t, res, http.StatusOK, "month param")
	if page := body(t, res); !strings.Contains(page, "November 2026") {
		t.Fatalf("month=2026-11 in America/New_York rendered the wrong month: %q", firstLine(page))
	}
}

// TestAPIDaysSpanBoundaries: 366 inclusive days is allowed, 367 rejected
// (the check is > not >=).
func TestAPIDaysSpanBoundaries(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "span@example.com")

	res := ts.apiCall(t, "GET", "/api/v1/days?from=2026-01-01&to=2027-01-01", secret, "", "")
	mustStatus(t, res, http.StatusOK, "366-day span allowed")

	res = ts.apiCall(t, "GET", "/api/v1/days?from=2026-01-01&to=2027-01-02", secret, "", "")
	mustStatus(t, res, http.StatusBadRequest, "367-day span rejected")
}

// TestBulkExactTotalBoundaries: exactly 10000 days is allowed, 10001 is
// rejected (the cap check is > not >=).
func TestBulkExactTotalBoundaries(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "cap@example.com")

	days := func(n int) []client.Day {
		start := time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
		out := make([]client.Day, 0, n)
		for i := 0; i < n; i++ {
			out = append(out, client.Day{
				Date:   start.AddDate(0, 0, i).Format("2006-01-02"),
				Status: client.StatusHome,
			})
		}
		return out
	}

	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{Days: days(10000)})
	mustStatus(t, res, http.StatusOK, "exactly 10000 days allowed")
	if out.Applied != 10000 {
		t.Fatalf("applied = %d, want 10000", out.Applied)
	}

	res, _, _ = apiBulk(t, ts, secret, client.BulkRequest{Days: days(10001)})
	mustStatus(t, res, http.StatusBadRequest, "10001 days rejected")
}

// TestRegisterPasswordBoundaries: 7 chars rejected, 72 accepted, 73 rejected
// with a validation message (bcrypt's 72-byte cap used to surface as a 500).
func TestRegisterPasswordBoundaries(t *testing.T) {
	ts := newTestServer(t)

	c1 := ts.client()
	res := ts.postForm(t, c1, "/register", url.Values{
		"name": {"Short"}, "email": {"short@example.com"}, "password": {"short12"},
	})
	mustStatus(t, res, http.StatusOK, "7-char password re-renders")
	if page := body(t, res); !strings.Contains(page, "at least 8") {
		t.Fatalf("missing min-length error: %q", firstLine(page))
	}

	c2 := ts.client()
	res = ts.postForm(t, c2, "/register", url.Values{
		"name": {"Exact"}, "email": {"exact@example.com"}, "password": {strings.Repeat("a", 72)},
	})
	mustStatus(t, res, http.StatusSeeOther, "72-char password accepted")

	c3 := ts.client()
	res = ts.postForm(t, c3, "/register", url.Values{
		"name": {"Long"}, "email": {"long@example.com"}, "password": {strings.Repeat("a", 73)},
	})
	mustStatus(t, res, http.StatusOK, "73-char password re-renders")
	if page := body(t, res); !strings.Contains(page, "at most 72") {
		t.Fatalf("missing max-length error (was a 500 before): %q", firstLine(page))
	}
}

// TestRegisterInvalidEmail: non-email input is rejected by validation.
func TestRegisterInvalidEmail(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	res := ts.postForm(t, c, "/register", url.Values{
		"name": {"NoAt"}, "email": {"not-an-email"}, "password": {"secretpassword"},
	})
	mustStatus(t, res, http.StatusOK, "invalid email re-renders")
	if page := body(t, res); !strings.Contains(page, "valid email") {
		t.Fatalf("missing email validation error: %q", firstLine(page))
	}
}

// TestReportRendersAllTwelveMonthsIncludingDecember: the year table always
// has 12 rows and a Dec 31 entry shows up in both page and CSV.
func TestReportRendersAllTwelveMonthsIncludingDecember(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)
	u, _ := ts.store.UserByEmail(t.Context(), "ben@example.com")

	if err := ts.store.UpsertDay(t.Context(), u.ID, "2026-12-31", "sick"); err != nil {
		t.Fatal(err)
	}

	res := ts.mustGet(t, c, "/report?year=2026")
	mustStatus(t, res, http.StatusOK, "report page")
	page := body(t, res)
	for _, m := range []string{"January", "February", "March", "April", "May", "June",
		"July", "August", "September", "October", "November", "December"} {
		if !strings.Contains(page, m) {
			t.Fatalf("report missing month %s", m)
		}
	}

	res = ts.mustGet(t, c, "/report.csv?year=2026")
	mustStatus(t, res, http.StatusOK, "report csv")
	csv := body(t, res)
	if !strings.Contains(csv, "December,0,0,0,1") {
		t.Fatalf("csv missing December sick count (Dec 31): %q", firstLine(csv))
	}
	if !strings.Contains(csv, "Total,") {
		t.Fatal("csv missing Total row")
	}
}

// TestBulkRangesFormWeekendInclusionAndGaps: the weekends checkbox on an
// HTML range applies Sat+Sun; a gap in the row numbering is rejected.
func TestBulkRangesFormWeekendInclusionAndGaps(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	// Sat 2026-12-05 + Sun 2026-12-06 with weekends included.
	res := ts.postForm(t, c, "/bulk/ranges", url.Values{
		"from-0":     {"2026-12-05"},
		"to-0":       {"2026-12-06"},
		"status-0":   {"home"},
		"weekends-0": {"on"},
	})
	mustStatus(t, res, http.StatusOK, "weekend-inclusive range")
	if page := body(t, res); !strings.Contains(page, ">2</strong>") {
		t.Fatalf("expected 2 applied: %q", firstLine(page))
	}

	// Gap: row 0 empty, row 1 filled — must be rejected, not silently applied.
	res = ts.postForm(t, c, "/bulk/ranges", url.Values{
		"from-1":   {"2026-12-07"},
		"to-1":     {"2026-12-08"},
		"status-1": {"office"},
	})
	mustStatus(t, res, http.StatusOK, "gap rejection")
	if page := body(t, res); !strings.Contains(page, "contiguous") {
		t.Fatalf("gap not rejected: %q", firstLine(page))
	}
}

// TestTouchTokenDebounced: back-to-back API calls must not bump
// last_used_at twice within the 5-minute window.
func TestTouchTokenDebounced(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "debounce@example.com")

	res := ts.apiCall(t, "GET", "/api/v1/me", secret, "", "")
	mustStatus(t, res, http.StatusOK, "first call")
	tokens, _ := ts.store.ListTokens(t.Context(), u.ID)
	if tokens[0].LastUsedAt == nil {
		t.Fatal("last_used_at not set on first use")
	}
	first := *tokens[0].LastUsedAt

	res = ts.apiCall(t, "GET", "/api/v1/me", secret, "", "")
	mustStatus(t, res, http.StatusOK, "second call")
	tokens, _ = ts.store.ListTokens(t.Context(), u.ID)
	if *tokens[0].LastUsedAt != first {
		t.Fatal("last_used_at bumped within the debounce window")
	}
}

// TestPostDaysRejectsBadInput: unknown status and impossible dates are 400s
// that write nothing.
func TestPostDaysRejectsBadInput(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)
	u, _ := ts.store.UserByEmail(t.Context(), "ben@example.com")

	res := ts.postForm(t, c, "/days", url.Values{"date": {"2026-11-05"}, "status": {"bogus"}})
	mustStatus(t, res, http.StatusBadRequest, "unknown status")

	res = ts.postForm(t, c, "/days", url.Values{"date": {"2026-02-31"}, "status": {"home"}})
	mustStatus(t, res, http.StatusBadRequest, "impossible date")

	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-11-01", "2026-11-30")
	if err != nil || len(days) != 0 {
		t.Fatalf("invalid POST /days wrote rows: %v (%v)", days, err)
	}
}

// TestAPIUnknownRouteAndMethodUseJSONEnvelope: /api/v1 errors are JSON with
// code not_found for unknown routes and wrong methods (docs/api.md contract).
func TestAPIUnknownRouteAndMethodUseJSONEnvelope(t *testing.T) {
	ts := newTestServer(t)

	res := ts.apiCall(t, "GET", "/api/v1/nope", "", "", "")
	mustStatus(t, res, http.StatusNotFound, "unknown api route")
	assertAPIErrorCode(t, body(t, res), "not_found")

	res = ts.apiCall(t, "POST", "/api/v1/me", "", "", "")
	mustStatus(t, res, http.StatusMethodNotAllowed, "wrong method on /api/v1/me")
	assertAPIErrorCode(t, body(t, res), "not_found")
}

func assertAPIErrorCode(t *testing.T, resBody, want string) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(resBody), &env); err != nil {
		t.Fatalf("api error not JSON: %q", firstLine(resBody))
	}
	if env.Error.Code != want {
		t.Fatalf("error code = %q, want %q", env.Error.Code, want)
	}
}

// TestCSVParserCommentsFieldCountsAndRowNumbers: single-column comments and
// blank lines are skipped, wrong-field-count rows are reported WITHOUT
// aborting the parse, and row numbers count physical lines.
func TestCSVParserCommentsFieldCountsAndRowNumbers(t *testing.T) {
	csvText := strings.Join([]string{
		"date,status",      // line 1 header
		"",                 // line 2 blank
		"# a comment",      // line 3 comment
		"2026-08-01,bogus", // line 4 bad status
		"2026-08-02,home",  // line 5 valid
		"bad,row,extra",    // line 6 three columns
	}, "\n")
	req, errs := parseBulkCSV(strings.NewReader(csvText))

	joined := strings.Join(errs, "|")
	if !strings.Contains(joined, "row 4:") || !strings.Contains(joined, "unknown status") {
		t.Fatalf("missing row 4 status error: %v", errs)
	}
	if !strings.Contains(joined, "row 6:") || !strings.Contains(joined, "want 2 columns") {
		t.Fatalf("parse aborted at the wrong-field-count row: %v", errs)
	}
	if len(req.Days) != 1 || req.Days[0].Date != "2026-08-02" {
		t.Fatalf("valid row after errors not collected: %+v", req.Days)
	}
}

// TestCSVParserErrorCap: runaway error collection stops at the cap.
func TestCSVParserErrorCap(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("date,status\n")
	for i := 0; i < 200; i++ {
		sb.WriteString("not-a-date,home\n")
	}
	_, errs := parseBulkCSV(strings.NewReader(sb.String()))
	if len(errs) > maxBulkErrors+1 {
		t.Fatalf("error cap not enforced: %d errors", len(errs))
	}
	if errs[len(errs)-1] != "too many errors; aborting" {
		t.Fatalf("missing abort marker: %v", errs[len(errs)-1:])
	}
}

// TestLoginRegisterLinkGated: the login page only links to /register while
// signup is open (the link 404s otherwise).
func TestLoginRegisterLinkGated(t *testing.T) {
	open := newTestServer(t)
	res := open.mustGet(t, open.client(), "/login")
	if page := body(t, res); !strings.Contains(page, `href="/register"`) {
		t.Fatal("register link missing while signup is open")
	}

	closed := newTestServerWithConfig(t, Config{RegistrationOpen: false})
	res = closed.mustGet(t, closed.client(), "/login")
	if page := body(t, res); strings.Contains(page, `href="/register"`) {
		t.Fatal("register link shown while signup is closed")
	}
}
