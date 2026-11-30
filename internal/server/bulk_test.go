package server

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"wobin/internal/client"
)

// apiBulk posts a bulk request via the JSON API and decodes the summary.
func apiBulk(t *testing.T, ts *testServer, secret string, req client.BulkRequest) (*http.Response, client.BulkResponse, string) {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	res := ts.apiCall(t, "POST", "/api/v1/days/bulk", secret, "application/json", string(b))
	raw := body(t, res)
	var out client.BulkResponse
	_ = json.Unmarshal([]byte(raw), &out)
	return res, out, raw
}

func TestBulkWeekendSkipping(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	// 2026-12-21 (Mon) .. 2026-12-27 (Sun): 5 weekdays, 2 weekend days.
	res, out, raw := apiBulk(t, ts, secret, client.BulkRequest{
		Ranges: []client.Range{{From: "2026-12-21", To: "2026-12-27", Status: client.StatusVacation}},
	})
	mustStatus(t, res, http.StatusOK, "bulk range")
	if out.Applied != 5 || out.Skipped != 2 {
		t.Fatalf("applied=%d skipped=%d, want 5/2 (%s)", out.Applied, out.Skipped, raw)
	}

	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-12-21", "2026-12-27")
	if err != nil || len(days) != 5 {
		t.Fatalf("want 5 stored days, got %v (%v)", days, err)
	}
	for _, d := range days {
		if d.Date == "2026-12-26" || d.Date == "2026-12-27" {
			t.Fatalf("weekend %s was not skipped", d.Date)
		}
	}
}

func TestBulkIncludeWeekends(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{
		Ranges: []client.Range{{
			From: "2026-12-21", To: "2026-12-27",
			Status: client.StatusVacation, IncludeWeekends: true,
		}},
	})
	mustStatus(t, res, http.StatusOK, "bulk include weekends")
	if out.Applied != 7 || out.Skipped != 0 {
		t.Fatalf("applied=%d skipped=%d, want 7/0", out.Applied, out.Skipped)
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-12-21", "2026-12-27")
	if err != nil || len(days) != 7 {
		t.Fatalf("want 7 stored days, got %v (%v)", days, err)
	}
}

func TestBulkExplicitDayNeverSkipped(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	// 2026-12-26 is a Saturday, but explicit days are never weekend-skipped.
	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{
		Days: []client.Day{{Date: "2026-12-26", Status: client.StatusHome}},
	})
	mustStatus(t, res, http.StatusOK, "bulk explicit day")
	if out.Applied != 1 || out.Skipped != 0 {
		t.Fatalf("applied=%d skipped=%d, want 1/0", out.Applied, out.Skipped)
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-12-26", "2026-12-26")
	if err != nil || len(days) != 1 || days[0].Status != "home" {
		t.Fatalf("explicit Saturday missing: %v (%v)", days, err)
	}
}

func TestBulkYearBoundary(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{
		Ranges: []client.Range{{
			From: "2026-12-30", To: "2027-01-03",
			Status: client.StatusVacation, IncludeWeekends: true,
		}},
	})
	mustStatus(t, res, http.StatusOK, "bulk year boundary")
	if out.Applied != 5 {
		t.Fatalf("applied=%d, want 5", out.Applied)
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2027-01-01", "2027-01-03")
	if err != nil || len(days) != 3 {
		t.Fatalf("year-boundary days missing in 2027: %v (%v)", days, err)
	}
}

func TestBulkLastInRequestWins(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	// An explicit day sets home; a range covering the same date then sets
	// office. Ranges come after days in the request → office wins.
	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{
		Days:   []client.Day{{Date: "2026-05-04", Status: client.StatusHome}},
		Ranges: []client.Range{{From: "2026-05-04", To: "2026-05-04", Status: client.StatusOffice}},
	})
	mustStatus(t, res, http.StatusOK, "bulk overlap")
	if out.Applied != 1 {
		t.Fatalf("applied=%d, want 1 (deduplicated)", out.Applied)
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-05-04", "2026-05-04")
	if err != nil || len(days) != 1 || days[0].Status != "office" {
		t.Fatalf("last-in-request did not win: %v (%v)", days, err)
	}
}

func TestBulkAtomicAllOrNothing(t *testing.T) {
	ts := newTestServer(t)
	secret, u := ts.apiUser(t, "cli@example.com")

	// One valid day + one invalid range: 400, NOTHING written.
	res, _, raw := apiBulk(t, ts, secret, client.BulkRequest{
		Days:   []client.Day{{Date: "2026-06-01", Status: client.StatusHome}},
		Ranges: []client.Range{{From: "2026-06-10", To: "2026-06-01", Status: client.StatusSick}}, // from > to
	})
	mustStatus(t, res, http.StatusBadRequest, "bulk with invalid row")
	if !strings.Contains(raw, "validation") {
		t.Fatalf("expected validation error, got %q", firstLine(raw))
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-01-01", "2026-12-31")
	if err != nil || len(days) != 0 {
		t.Fatalf("invalid bulk wrote rows anyway: %v (%v)", days, err)
	}
}

func TestBulkSpanAndTotalLimits(t *testing.T) {
	ts := newTestServer(t)
	secret, _ := ts.apiUser(t, "cli@example.com")

	// Range span > 366 days.
	res, out, _ := apiBulk(t, ts, secret, client.BulkRequest{
		Ranges: []client.Range{{From: "2025-01-01", To: "2026-12-31", Status: client.StatusVacation}},
	})
	mustStatus(t, res, http.StatusBadRequest, "range span > 366")

	// Two 300-day ranges + one day > 10000? No — check the 10000 cap with
	// three overlapping 366-day weekend-inclusive ranges is fine, and a
	// genuinely oversized request fails: 28 ranges × 366 days ≫ 10000.
	var req client.BulkRequest
	for i := 0; i < 28; i++ {
		req.Ranges = append(req.Ranges, client.Range{
			From: "2030-01-01", To: "2030-12-31",
			Status: client.StatusVacation, IncludeWeekends: true,
		})
	}
	res, _, _ = apiBulk(t, ts, secret, req)
	mustStatus(t, res, http.StatusBadRequest, "bulk > 10000 days")

	// A single maximum-span range is allowed.
	res, out, _ = apiBulk(t, ts, secret, client.BulkRequest{
		Ranges: []client.Range{{From: "2026-01-01", To: "2027-01-01", Status: client.StatusVacation, IncludeWeekends: true}},
	})
	mustStatus(t, res, http.StatusOK, "366-day range is allowed")
	if out.Applied != 366 {
		t.Fatalf("366-day inclusive range applied=%d, want 366", out.Applied)
	}
}

// ---------------------------------------------------------------------------
// HTML bulk endpoints

func TestBulkRangesForm(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)

	res := ts.postForm(t, c, "/bulk/ranges", url.Values{
		"from-0":   {"2026-03-02"},
		"to-0":     {"2026-03-06"},
		"status-0": {"office"},
		// no weekends-0 checkbox → weekends skipped
	})
	mustStatus(t, res, http.StatusOK, "bulk ranges form")
	if page := body(t, res); !strings.Contains(page, ">5</strong>") {
		t.Fatalf("expected applied 5 in bulk-result partial: %q", firstLine(page))
	}
}

// postMultipart sends a multipart POST with the CSRF token attached.
func (ts *testServer) postMultipart(t *testing.T, c *http.Client, path, fileField, filename, content string) *http.Response {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile(fileField, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	tw, err := mw.CreateFormField("gorilla.csrf.Token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(ts.csrf(t, c))); err != nil {
		t.Fatal(err)
	}
	if err := mw.Close(); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("POST", ts.URL+path, &buf)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestBulkCSVHappyPath(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)
	u, _ := ts.store.UserByEmail(t.Context(), "ben@example.com")

	csv := "date,status\n2026-06-01,home\n2026-06-02,office\n2026-06-03,vacation\n"
	res := ts.postMultipart(t, c, "/bulk/csv", "file", "june.csv", csv)
	mustStatus(t, res, http.StatusOK, "csv upload")
	if page := body(t, res); !strings.Contains(page, ">3</strong>") {
		t.Fatalf("expected applied 3 in bulk-result partial: %q", firstLine(page))
	}
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-06-01", "2026-06-03")
	if err != nil || len(days) != 3 {
		t.Fatalf("csv days not applied: %v (%v)", days, err)
	}
}

func TestBulkCSVRowErrorsAndAtomicity(t *testing.T) {
	ts := newTestServer(t)
	c := ts.client()
	ts.registerAndLogin(t, c)
	u, _ := ts.store.UserByEmail(t.Context(), "ben@example.com")

	// Statuses are strict on the wire: "Work" (row 3 after the header) is
	// rejected as-is, and row 4 has an impossible date.
	csv := "date,status\n2026-07-01,home\n2026-07-02,Work\n2026-07-32,home\n"
	res := ts.postMultipart(t, c, "/bulk/csv", "file", "bad.csv", csv)
	mustStatus(t, res, http.StatusOK, "csv upload with errors")
	page := body(t, res)
	if !strings.Contains(page, "row 3:") {
		t.Fatalf("missing per-row error for the bad status row: %q", firstLine(page))
	}
	if !strings.Contains(page, "row 4:") {
		t.Fatalf("missing per-row error for the bad date row: %q", firstLine(page))
	}
	if strings.Contains(page, `>3</strong>`) || strings.Contains(page, `>1</strong>`) {
		t.Fatal("csv with errors must not report applied days")
	}
	// Atomic: the valid row was NOT written.
	days, err := ts.store.ListDays(t.Context(), u.ID, "2026-07-01", "2026-07-31")
	if err != nil || len(days) != 0 {
		t.Fatalf("invalid csv still wrote rows: %v (%v)", days, err)
	}
}

var _ = io.Discard // silence import when helpers shift
