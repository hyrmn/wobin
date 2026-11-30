package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestAPIRejectsMissingOrBadToken(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "cli@example.com")

	// Missing token.
	res := ts.apiCall(t, "GET", "/api/v1/me", "", "", "")
	mustStatus(t, res, http.StatusUnauthorized, "no token")
	assertAuthError(t, body(t, res))

	// Bad token.
	res = ts.apiCall(t, "GET", "/api/v1/me", "wob_definitely-not-it", "", "")
	mustStatus(t, res, http.StatusUnauthorized, "bad token")
	assertAuthError(t, body(t, res))

	// A tampered but well-formed token (wrong hash) is rejected too.
	res = ts.apiCall(t, "GET", "/api/v1/me", secret+"x", "", "")
	mustStatus(t, res, http.StatusUnauthorized, "tampered token")

	// No token, no CSRF: the API is entirely outside the CSRF wrapper.
	res = ts.apiCall(t, "PUT", "/api/v1/days/2026-11-05", "", "application/json", `{"status":"home"}`)
	mustStatus(t, res, http.StatusUnauthorized, "PUT without token")
}

func assertAuthError(t *testing.T, resBody string) {
	t.Helper()
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(resBody), &env); err != nil {
		t.Fatalf("error envelope is not JSON: %q", firstLine(resBody))
	}
	if env.Error.Code != "auth" {
		t.Fatalf("error code = %q, want auth", env.Error.Code)
	}
}

func TestAPIMe(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "cli@example.com")

	res := ts.apiCall(t, "GET", "/api/v1/me", secret, "", "")
	mustStatus(t, res, http.StatusOK, "me")
	var u struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(res.Body).Decode(&u); err != nil {
		t.Fatal(err)
	}
	if u.Email != "cli@example.com" || u.Name != "Test User" || u.ID == 0 {
		t.Fatalf("unexpected me payload: %+v", u)
	}
}

func TestAPIDaysPutOverwriteDelete(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	put := func(date, status string) *http.Response {
		return ts.apiCall(t, "PUT", "/api/v1/days/"+date, secret, "application/json",
			`{"status":"`+status+`"}`)
	}

	// Upsert.
	res := put("2026-11-05", "home")
	mustStatus(t, res, http.StatusNoContent, "PUT day")

	// Overwrite on repeat.
	res = put("2026-11-05", "office")
	mustStatus(t, res, http.StatusNoContent, "PUT day overwrite")

	// GET lists the last value.
	res = ts.apiCall(t, "GET", "/api/v1/days?from=2026-11-01&to=2026-11-30", secret, "", "")
	mustStatus(t, res, http.StatusOK, "GET days")
	var list struct {
		Days []struct {
			Date   string `json:"date"`
			Status string `json:"status"`
		} `json:"days"`
	}
	if err := json.NewDecoder(res.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Days) != 1 || list.Days[0].Date != "2026-11-05" || list.Days[0].Status != "office" {
		t.Fatalf("unexpected days list: %+v", list)
	}

	// DELETE is idempotent: always 204, even when nothing was there.
	for i := 0; i < 2; i++ {
		res = ts.apiCall(t, "DELETE", "/api/v1/days/2026-11-05", secret, "", "")
		mustStatus(t, res, http.StatusNoContent, "DELETE day")
	}

	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-11-01", "2026-11-30")
	if err != nil || len(days) != 0 {
		t.Fatalf("day still in store after delete: %v %v", days, err)
	}
}

func TestAPIValidation(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "cli@example.com")

	// Impossible calendar date.
	res := ts.apiCall(t, "PUT", "/api/v1/days/2026-02-31", secret, "application/json", `{"status":"home"}`)
	mustStatus(t, res, http.StatusBadRequest, "2026-02-31 must be rejected")
	if b := body(t, res); !strings.Contains(b, "validation") {
		t.Fatalf("expected validation error code, got %q", firstLine(b))
	}

	// Non-lowercase status: the wire is strict, no normalization.
	res = ts.apiCall(t, "PUT", "/api/v1/days/2026-02-05", secret, "application/json", `{"status":"Home"}`)
	mustStatus(t, res, http.StatusBadRequest, "capitalized status must be rejected")

	// GET requires both from and to.
	res = ts.apiCall(t, "GET", "/api/v1/days?from=2026-01-01", secret, "", "")
	mustStatus(t, res, http.StatusBadRequest, "missing to")

	// GET span is capped at 366 days.
	res = ts.apiCall(t, "GET", "/api/v1/days?from=2025-01-01&to=2026-06-01", secret, "", "")
	mustStatus(t, res, http.StatusBadRequest, "span > 366 days")

	// from after to.
	res = ts.apiCall(t, "GET", "/api/v1/days?from=2026-06-02&to=2026-06-01", secret, "", "")
	mustStatus(t, res, http.StatusBadRequest, "from after to")
}

func TestPATLastUsedBumped(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	res := ts.apiCall(t, "GET", "/api/v1/me", secret, "", "")
	mustStatus(t, res, http.StatusOK, "me")

	tokens, err := ts.store.ListTokens(t.Context(), u.ID)
	if err != nil || len(tokens) != 1 {
		t.Fatalf("tokens: %v %v", tokens, err)
	}
	if tokens[0].LastUsedAt == nil {
		t.Fatal("last_used_at was not bumped by the API call")
	}
}

func TestAPIDaysArePerUser(t *testing.T) {
	ts := newTestServer(t)
	secretA, uA := ts.apiUser(t, "a@example.com")
	_, uB := ts.apiUser(t, "b@example.com")

	res := ts.apiCall(t, "PUT", "/api/v1/days/2026-11-05", secretA, "application/json", `{"status":"home"}`)
	mustStatus(t, res, http.StatusNoContent, "user A PUT")

	daysB, err := ts.store.ListDays(t.Context(), uB.ID, "2026-11-01", "2026-11-30")
	if err != nil || len(daysB) != 0 {
		t.Fatalf("user B sees user A's day: %v %v", daysB, err)
	}
	if uA.ID == uB.ID {
		t.Fatal("apiUser created one user twice")
	}
}
