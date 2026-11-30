package server

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// TestCalendarGridContract asserts the day-cell test contract: every real
// cell renders data-date="YYYY-MM-DD" and data-status="…" (empty unset).
func TestCalendarGridContract(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	res := ts.mustGet(t, c, "/?month=2026-11")
	mustStatus(t, res, http.StatusOK, "calendar page")
	page := body(t, res)

	for _, want := range []string{
		`data-date="2026-11-01"`,
		`data-date="2026-11-30"`, // 2026-11-30 is a Monday
		`data-status=""`,
		`/?month=2026-10`, // prev nav
		`/?month=2026-12`, // next nav
	} {
		if !strings.Contains(page, want) {
			t.Errorf("calendar page missing %q", want)
		}
	}
}

func TestPostDaysSetOverwriteClear(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	set := func(date, status string) string {
		res := ts.postForm(t, c, "/days", url.Values{"date": {date}, "status": {status}})
		mustStatus(t, res, http.StatusOK, "POST /days "+date+"="+status)
		return body(t, res)
	}

	// Set → the grid partial carries the status.
	page := set("2026-11-05", "home")
	if !strings.Contains(page, `data-date="2026-11-05" data-status="home"`) {
		// attribute order may differ between page/partial; check both parts
		if !strings.Contains(page, `data-date="2026-11-05"`) || !strings.Contains(page, `data-status="home"`) {
			t.Fatalf("grid missing home status for 2026-11-05:\n%s", firstLine(page))
		}
	}

	// Overwrite → the same cell now shows the new status, not the old.
	page = set("2026-11-05", "office")
	if strings.Contains(page, `data-status="home"`) {
		t.Fatal("grid still shows the overwritten home status")
	}
	if !strings.Contains(page, `data-status="office"`) {
		t.Fatal("grid missing overwritten office status")
	}

	// Clear (empty status) → the day is removed.
	page = set("2026-11-05", "")
	if !strings.Contains(page, `data-date="2026-11-05"`) {
		t.Fatal("grid lost the day cell entirely")
	}
	// The cell must exist with an empty status; no other status may remain.
	sect := cellSection(page, "2026-11-05")
	if strings.Contains(sect, `data-status="office"`) || strings.Contains(sect, `data-status="home"`) {
		t.Fatalf("cleared day still has a status:\n%s", sect)
	}

	// And the store agrees.
	u, err := ts.store.UserByEmail(t.Context(), "ben@example.com")
	if err != nil || u == nil {
		t.Fatalf("session user missing: %v", err)
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-11-01", "2026-11-30")
	if err != nil || len(days) != 0 {
		t.Fatalf("cleared day still in store: %v %v", days, err)
	}
}

// cellSection extracts the day-cell button HTML for one date.
func cellSection(page, date string) string {
	i := strings.Index(page, `data-date="`+date+`"`)
	if i < 0 {
		return ""
	}
	lo := max(0, i-200)
	return page[lo : i+200]
}

// TestPostDaysMonthOverride: a hidden month=YYYY-MM field makes the partial
// render THAT month's grid, not the posted date's month.
func TestPostDaysMonthOverride(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	res := ts.postForm(t, c, "/days", url.Values{
		"date":   {"2026-11-05"},
		"status": {"sick"},
		"month":  {"2026-12"},
	})
	mustStatus(t, res, http.StatusOK, "POST /days with month override")
	page := body(t, res)
	if !strings.Contains(page, `data-date="2026-12-01"`) {
		t.Fatal("partial did not render the requested month (2026-12)")
	}
	if strings.Contains(page, `data-date="2026-11-05"`) {
		t.Fatal("partial rendered the date's own month instead of the override")
	}
	if !strings.Contains(page, `data-date="2026-12-05" data-status="sick"`) {
		// partial rendering of the set day is within December? No — the day
		// was 2026-11-05; just make sure December grid is empty of statuses.
		if strings.Contains(page, `data-status="sick"`) {
			t.Fatal("November status leaked into December grid")
		}
	}
}

func TestMonthlyCountsRender(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	for _, d := range []string{"2026-11-02", "2026-11-03"} {
		res := ts.postForm(t, c, "/days", url.Values{"date": {d}, "status": {"home"}})
		mustStatus(t, res, http.StatusOK, "set "+d)
	}

	res := ts.mustGet(t, c, "/?month=2026-11")
	page := body(t, res)
	// The legend renders the server-side count inside the counts span.
	if !strings.Contains(page, `x-text="counts.home">2<`) {
		t.Fatalf("month page does not show home count 2")
	}
}

func TestSettingsTokenFlow(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	// Empty list renders.
	res := ts.mustGet(t, c, "/settings")
	mustStatus(t, res, http.StatusOK, "GET /settings")

	// Create → one-time reveal contains the wob_ secret.
	res = ts.postForm(t, c, "/settings/tokens", url.Values{"name": {"work laptop"}})
	mustStatus(t, res, http.StatusOK, "create token")
	page := body(t, res)
	i := strings.Index(page, "wob_")
	if i < 0 {
		t.Fatal("token reveal partial does not contain the wob_ secret")
	}
	secret := page[i:]
	if j := strings.IndexAny(secret, `<"`); j > 0 {
		secret = secret[:j]
	}
	if len(secret) < 30 {
		t.Fatalf("suspiciously short token %q", secret)
	}

	// The stored hash is the sha256 of the secret, never the secret itself.
	hash := hashToken(secret)
	tok, err := ts.store.TokenByHash(t.Context(), hash)
	if err != nil || tok == nil {
		t.Fatalf("token not stored by sha256 hash: %v", err)
	}

	// The settings page lists the token by name.
	res = ts.mustGet(t, c, "/settings")
	if page := body(t, res); !strings.Contains(page, "work laptop") {
		t.Fatal("settings page does not list the created token name")
	}

	// Revoke → the token disappears from the list and stops authenticating.
	res = ts.postForm(t, c, "/settings/tokens/revoke", url.Values{"id": {"1"}})
	mustStatus(t, res, http.StatusOK, "revoke token")
	if page := body(t, res); strings.Contains(page, "work laptop") {
		t.Fatal("revoked token still listed")
	}
	res = ts.apiCall(t, "GET", "/api/v1/me", secret, "", "")
	mustStatus(t, res, http.StatusUnauthorized, "revoked token must 401")
}

func TestReportPages(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	for _, d := range []string{"2026-01-05", "2026-02-05", "2026-02-06"} {
		res := ts.postForm(t, c, "/days", url.Values{"date": {d}, "status": {"home"}})
		mustStatus(t, res, http.StatusOK, "set "+d)
	}

	res := ts.mustGet(t, c, "/report?year=2026")
	mustStatus(t, res, http.StatusOK, "report page")
	page := body(t, res)
	if !strings.Contains(page, "January") || !strings.Contains(page, "February") {
		t.Fatal("report page missing month rows")
	}

	res = ts.mustGet(t, c, "/report.csv?year=2026")
	mustStatus(t, res, http.StatusOK, "report csv")
	csv := body(t, res)
	for _, want := range []string{"month,home,office,vacation,sick", "January,1,0,0,0", "February,2,0,0,0", "Total,3,0,0,0"} {
		if !strings.Contains(csv, want) {
			t.Errorf("report csv missing %q", want)
		}
	}
}

func TestTemplateCSVHasNoComments(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	res := ts.mustGet(t, c, "/bulk/template.csv")
	mustStatus(t, res, http.StatusOK, "template csv")
	csv := body(t, res)
	if strings.Contains(csv, "#") {
		t.Fatalf("template contains a comment line: %q", firstLine(csv))
	}
	if !strings.HasPrefix(csv, "date,status\n") {
		t.Fatalf("template must start with the header: %q", firstLine(csv))
	}
}

// ---------------------------------------------------------------------------
// Regression tests for the two frontend-reported dev bugs

// TestCSRFOriginPlainHTTP: over plain HTTP with insecure cookies, a POST
// carrying an Origin header must NOT be rejected as ErrBadOrigin (the
// plaintextHTTP marker must be applied).
func TestCSRFOriginPlainHTTP(t *testing.T) {
	ts := newTestServerWithConfig(t, Config{RegistrationOpen: true}) // CookieSecure=false
	c := ts.client()

	vals := url.Values{
		"name":               {"Ben"},
		"email":              {"ben@example.com"},
		"password":           {"secretpassword"},
		"gorilla.csrf.Token": {ts.csrf(t, c)},
	}
	req, err := http.NewRequest("POST", ts.URL+"/register", strings.NewReader(vals.Encode()))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", ts.URL)
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode == http.StatusForbidden {
		t.Fatalf("POST with Origin over plain HTTP was CSRF-rejected: %s", firstLine(body(t, res)))
	}
	mustStatus(t, res, http.StatusSeeOther, "register with Origin header")
}

// TestDevBypassDays: with the dev auth bypass on, POST /days must write for
// the fabricated user (the dev row must exist so the FK holds) and return
// the grid partial with the new status.
func TestDevBypassDays(t *testing.T) {
	ts := newTestServerWithConfig(t, Config{DevAuthBypass: true})
	c := ts.client()

	res := ts.postForm(t, c, "/days", url.Values{"date": {"2026-11-05"}, "status": {"home"}})
	mustStatus(t, res, http.StatusOK, "POST /days under dev bypass")
	page := body(t, res)
	if !strings.Contains(page, `data-date="2026-11-05"`) || !strings.Contains(page, `data-status="home"`) {
		t.Fatalf("dev-bypass day write failed or grid lacks status:\n%s", firstLine(page))
	}
}
