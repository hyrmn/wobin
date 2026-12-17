package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wobin/internal/client"
	"wobin/internal/server/store"
)

// ---------------------------------------------------------------------------
// Rendering

// render executes the named page template ("layout" shell) with data.
func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, data any) {
	s.execute(w, r, name, "layout", data)
}

// renderPartial executes a non-layout template (htmx partial responses).
func (s *Server) renderPartial(w http.ResponseWriter, r *http.Request, set, name string, data any) {
	s.execute(w, r, set, name, data)
}

func (s *Server) execute(w http.ResponseWriter, r *http.Request, set, name string, data any) {
	tpl, ok := s.tpls[set]
	if !ok {
		http.Error(w, "unknown page", http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := tpl.ExecuteTemplate(&buf, name, page{Request: r, Data: data}); err != nil {
		slog.Error("render", "set", set, "template", name, "err", err)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = buf.WriteTo(w)
}

// ---------------------------------------------------------------------------
// Calendar view data (template contract, see docs/design.md)

// DayCell is one calendar cell.
type DayCell struct {
	Date        string // ISO YYYY-MM-DD, "" for padding cells
	Status      string // client.Status slug, "" when unset
	ShortStatus string // compact label: HOME/OFF/VAC/SICK, "" when unset
	AriaLabel   string // human-readable, e.g. "Sunday 30 November, Home"
	DayNum      int
	Weekend     bool
	Today       bool
	Outside     bool // padding cell outside the month
}

// MonthView is the data for the calendar page and its grid partial.
type MonthView struct {
	Label        string // "November 2026"
	Prev         string // "YYYY-MM" of previous month
	Next         string // "YYYY-MM" of next month
	Current      string // "YYYY-MM"
	Weeks        [][]DayCell
	Counts       map[string]int // per-status totals for the month
	SelectedDate string
}

// statusNames and shortStatus map slugs to human-readable and compact labels.
var (
	statusNames = map[string]string{
		"home":     "Home",
		"office":   "Office",
		"vacation": "Vacation",
		"sick":     "Sick",
	}
	shortStatus = map[string]string{
		"home":     "HOME",
		"office":   "OFF",
		"vacation": "VAC",
		"sick":     "SICK",
	}
)

// buildMonth renders the Monday-first grid for the month containing t;
// statuses and counts are filled from the database.
func buildMonth(t time.Time, loc *time.Location) MonthView {
	t = t.In(loc)
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, loc)
	offset := (int(first.Weekday()) + 6) % 7 // Monday = 0

	var cells []DayCell
	for i := 0; i < offset; i++ {
		cells = append(cells, DayCell{Outside: true})
	}
	now := time.Now().In(loc)
	daysInMonth := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, loc).Day()
	for d := 1; d <= daysInMonth; d++ {
		date := time.Date(t.Year(), t.Month(), d, 0, 0, 0, 0, loc)
		wd := (int(date.Weekday()) + 6) % 7
		cells = append(cells, DayCell{
			Date:      date.Format("2006-01-02"),
			AriaLabel: date.Format("Monday 2 January"),
			DayNum:    d,
			Weekend:   wd >= 5,
			Today:     date.Format("2006-01-02") == now.Format("2006-01-02"),
		})
	}
	for len(cells)%7 != 0 {
		cells = append(cells, DayCell{Outside: true})
	}

	weeks := make([][]DayCell, 0, 6)
	for i := 0; i < len(cells); i += 7 {
		weeks = append(weeks, cells[i:i+7])
	}

	prev := first.AddDate(0, -1, 0)
	next := first.AddDate(0, 1, 0)
	return MonthView{
		Label:   first.Format("January 2006"),
		Prev:    prev.Format("2006-01"),
		Next:    next.Format("2006-01"),
		Current: first.Format("2006-01"),
		Weeks:   weeks,
		Counts:  map[string]int{},
	}
}

func (s *Server) monthFromParam(r *http.Request) time.Time {
	if v := r.URL.Query().Get("month"); len(v) == 7 {
		// ParseInLocation: a plain time.Parse yields UTC midnight, which
		// .In(loc) then shifts back a day in zones west of UTC and renders
		// the WRONG month (e.g. America/New_York: 2026-11-01T00:00Z is
		// 2026-10-31 locally).
		if t, err := time.ParseInLocation("2006-01", v, s.cfg.Location); err == nil {
			return t
		}
	}
	return time.Now().In(s.cfg.Location)
}

func (s *Server) yearFromParam(r *http.Request) int {
	if v := r.URL.Query().Get("year"); v != "" {
		if y, err := strconv.Atoi(v); err == nil && y >= 1970 && y <= 2200 {
			return y
		}
	}
	return time.Now().In(s.cfg.Location).Year()
}

// ---------------------------------------------------------------------------
// Page handlers

func (s *Server) pageLogin(w http.ResponseWriter, r *http.Request) {
	// The template hides the "Create one" link when signup is closed —
	// linking to /register there would 404.
	s.render(w, r, "login", loginData{RegistrationOpen: s.cfg.RegistrationOpen})
}

func (s *Server) pageRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		http.NotFound(w, r)
		return
	}
	s.render(w, r, "register", nil)
}

func (s *Server) pageBulk(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "bulk", struct{ Today string }{time.Now().In(s.cfg.Location).Format("2006-01-02")})
}

// fillMonth loads the user's entries for mv's month into the cells and the
// per-status Counts map.
func (s *Server) fillMonth(ctx context.Context, u *store.User, mv *MonthView) {
	first := mv.Current + "-01"
	t, err := time.Parse("2006-01", mv.Current)
	if err != nil {
		slog.Error("fillMonth month", "err", err)
		return
	}
	last := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, s.cfg.Location).Format("2006-01-02")
	days, err := s.store.ListDays(ctx, u.ID, first, last)
	if err != nil {
		slog.Error("fillMonth list", "err", err)
		return
	}
	byDate := map[string]string{}
	for _, d := range days {
		byDate[d.Date] = d.Status
	}
	for wi := range mv.Weeks {
		for ci := range mv.Weeks[wi] {
			c := &mv.Weeks[wi][ci]
			if c.Date != "" {
				c.Status = byDate[c.Date]
				if c.Status != "" {
					c.ShortStatus = shortStatus[c.Status]
					c.AriaLabel += ", " + statusNames[c.Status]
				}
			}
		}
	}
	counts, err := s.store.CountByStatus(ctx, u.ID, first, last)
	if err != nil {
		slog.Error("fillMonth counts", "err", err)
		return
	}
	mv.Counts = counts
}

func (s *Server) pageCalendar(w http.ResponseWriter, r *http.Request) {
	mv := buildMonth(s.monthFromParam(r), s.cfg.Location)
	s.fillMonth(r.Context(), userFrom(r), &mv)
	s.render(w, r, "calendar", mv)
}

// monthViewForDate builds a month grid — the one containing date, or the
// one named by month ("YYYY-MM") when the form carries it — filled from DB.
func (s *Server) monthViewForDate(ctx context.Context, u *store.User, date, month string) MonthView {
	// ParseInLocation keeps date-only values anchored to the configured
	// zone; time.Parse would yield UTC midnight and .In(loc) can shift the
	// whole month back a day west of UTC.
	t, err := time.ParseInLocation("2006-01-02", date, s.cfg.Location)
	if err != nil {
		t = time.Now().In(s.cfg.Location)
	}
	if month != "" {
		if m, err := time.ParseInLocation("2006-01", month, s.cfg.Location); err == nil {
			t = m
		}
	}
	mv := buildMonth(t, s.cfg.Location)
	s.fillMonth(ctx, u, &mv)
	return mv
}

// postDays is the htmx endpoint: form fields date + status ("" clears).
// It responds with the calendar-grid partial for the date's month.
func (s *Server) postDays(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	date := r.PostFormValue("date")
	status := client.ParseStatus(r.PostFormValue("status"))
	if !validISODate(date) {
		http.Error(w, "invalid date", http.StatusBadRequest)
		return
	}
	switch {
	case status == "":
		if _, err := s.store.DeleteDay(r.Context(), u.ID, date); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	case status.Valid():
		if err := s.store.UpsertDay(r.Context(), u.ID, date, string(status)); err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
	default:
		http.Error(w, "unknown status", http.StatusBadRequest)
		return
	}
	mv := s.monthViewForDate(r.Context(), u, date, r.PostFormValue("month"))
	s.renderPartial(w, r, "calendar", "calendar-grid", mv)
}

// bulkResult is the data shape for the "bulk-result" partial (see
// docs/followup.md).
type bulkResult struct {
	Applied int
	Skipped int
	Errors  []string
}

// postBulkRanges applies the bulk screen's range rows (fields from-N, to-N,
// status-N, weekends-N) and responds with the bulk-result partial.
func (s *Server) postBulkRanges(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	var req client.BulkRequest
	gapSeen := false
	for i := 0; i <= maxBulkRanges; i++ {
		from := r.PostFormValue("from-" + strconv.Itoa(i))
		to := r.PostFormValue("to-" + strconv.Itoa(i))
		if from == "" && to == "" {
			// Rows are contiguous, numbered from 0. An empty row ends the
			// scan UNLESS a later row carries data — then the form was
			// tampered with (or rows were dropped mid-stream); reject
			// instead of silently ignoring them.
			gapSeen = true
			continue
		}
		if gapSeen {
			s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: []string{"range rows must be contiguous"}})
			return
		}
		if len(req.Ranges) >= maxBulkRanges {
			s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: []string{fmt.Sprintf("too many ranges; limit is %d", maxBulkRanges)}})
			return
		}
		req.Ranges = append(req.Ranges, client.Range{
			From:            from,
			To:              to,
			Status:          client.ParseStatus(r.PostFormValue("status-" + strconv.Itoa(i))),
			IncludeWeekends: r.PostFormValue("weekends-"+strconv.Itoa(i)) != "",
		})
	}
	if len(req.Ranges) == 0 {
		s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: []string{"no range rows submitted"}})
		return
	}
	days, skipped, errs := expandBulk(req)
	if len(errs) > 0 {
		s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: errs})
		return
	}
	res := bulkResult{Skipped: skipped}
	if len(days) > 0 {
		applied, err := s.store.ApplyDays(r.Context(), u.ID, days)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		res.Applied = applied
	}
	s.renderPartial(w, r, "bulk", "bulk-result", res)
}

// maxCSVUpload caps the whole multipart CSV upload body (2 MiB — far above
// a 10,000-row date,status file, far below what a hostile client could push
// through r.FormFile's spill-to-disk path).
const maxCSVUpload = 2 << 20

// postBulkCSV imports a multipart CSV (field "file") and responds with the
// bulk-result partial: applied count plus per-row errors.
func (s *Server) postBulkCSV(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	r.Body = http.MaxBytesReader(w, r.Body, maxCSVUpload)
	file, _, err := r.FormFile("file")
	if err != nil {
		if errors.Is(err, http.ErrMissingFile) {
			s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: []string{"no CSV file uploaded"}})
			return
		}
		// MaxBytesReader tripped: the body exceeded the upload cap.
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: []string{"file too large (limit 2 MB)"}})
			return
		}
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	defer file.Close()
	req, errs := parseBulkCSV(file)
	if len(errs) > 0 {
		s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: errs})
		return
	}
	days, skipped, expandErrs := expandBulk(req)
	if len(expandErrs) > 0 {
		s.renderPartial(w, r, "bulk", "bulk-result", bulkResult{Errors: expandErrs})
		return
	}
	res := bulkResult{Skipped: skipped}
	if len(days) > 0 {
		applied, err := s.store.ApplyDays(r.Context(), u.ID, days)
		if err != nil {
			http.Error(w, "internal server error", http.StatusInternalServerError)
			return
		}
		res.Applied = applied
	}
	s.renderPartial(w, r, "bulk", "bulk-result", res)
}

// ---------------------------------------------------------------------------
// Settings: personal access tokens

// TokenView is one row of the settings page's token list.
type TokenView struct {
	ID         int64
	Name       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
}

// tokenViews projects store tokens for the settings page. Timestamps are
// converted to the configured location so "Created"/"Last used" show the
// user's local day, not UTC.
func tokenViews(tokens []*store.Token, loc *time.Location) []TokenView {
	views := make([]TokenView, 0, len(tokens))
	for _, t := range tokens {
		view := TokenView{
			ID:        t.ID,
			Name:      t.Name,
			CreatedAt: parseTimestamp(t.CreatedAt).In(loc),
		}
		if t.LastUsedAt != nil {
			lastUsed := parseTimestamp(*t.LastUsedAt).In(loc)
			view.LastUsedAt = &lastUsed
		}
		views = append(views, view)
	}
	return views
}

// parseTimestamp reads an RFC3339 timestamp written by the store. Values
// that do not parse become the zero time instead of breaking the page.
func parseTimestamp(value string) time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}
	}
	return parsed
}

func (s *Server) pageSettings(w http.ResponseWriter, r *http.Request) {
	tokens, err := s.store.ListTokens(r.Context(), userFrom(r).ID)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "settings", struct{ Tokens []TokenView }{tokenViews(tokens, s.cfg.Location)})
}

// newTokenSecret generates a fresh PAT: wob_<32 url-safe random bytes>.
func newTokenSecret() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return "wob_" + base64.RawURLEncoding.EncodeToString(raw), nil
}

// postTokenCreate generates a named PAT and reveals it exactly once via the
// "token-reveal" partial.
func (s *Server) postTokenCreate(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if s.cfg.DevAuthBypass {
		// Bypass sessions are fake and must not mint persistent credentials.
		http.Error(w, "token creation disabled in dev auth bypass mode", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	name := strings.TrimSpace(r.PostFormValue("name"))
	if name == "" {
		name = "token"
	}
	secret, err := newTokenSecret()
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if _, err := s.store.CreateToken(r.Context(), u.ID, name, hashToken(secret)); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	s.renderPartial(w, r, "settings", "token-reveal", struct{ Name, Token string }{name, secret})
}

// postTokenRevoke removes one token and responds with the refreshed
// "token-list" partial.
func (s *Server) postTokenRevoke(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid token id", http.StatusBadRequest)
		return
	}
	if _, err := s.store.RevokeToken(r.Context(), u.ID, id); err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	tokens, err := s.store.ListTokens(r.Context(), u.ID)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	s.renderPartial(w, r, "settings", "token-list", struct{ Tokens []TokenView }{tokenViews(tokens, s.cfg.Location)})
}

// ---------------------------------------------------------------------------
// Report

// MonthRow is one row of the yearly report table.
type MonthRow struct {
	Month  string
	Counts map[string]int
}

func (s *Server) reportData(ctx context.Context, u *store.User, year int) (months []MonthRow, err error) {
	counts, err := s.store.YearCounts(ctx, u.ID, year)
	if err != nil {
		return nil, err
	}
	for m := 1; m <= 12; m++ {
		key := fmt.Sprintf("%04d-%02d", year, m)
		row := MonthRow{Month: time.Month(m).String(), Counts: map[string]int{}}
		for st, n := range counts[key] {
			row.Counts[st] = n
		}
		months = append(months, row)
	}
	return months, nil
}

func (s *Server) pageReport(w http.ResponseWriter, r *http.Request) {
	year := s.yearFromParam(r)
	months, err := s.reportData(r.Context(), userFrom(r), year)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	s.render(w, r, "report", struct {
		Year   int
		Months []MonthRow
	}{year, months})
}

func (s *Server) reportCSV(w http.ResponseWriter, r *http.Request) {
	year := s.yearFromParam(r)
	months, err := s.reportData(r.Context(), userFrom(r), year)
	if err != nil {
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="wobin-report-%d.csv"`, year))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"month", "home", "office", "vacation", "sick"})
	totals := map[string]int{}
	for _, m := range months {
		_ = cw.Write([]string{
			m.Month,
			strconv.Itoa(m.Counts["home"]),
			strconv.Itoa(m.Counts["office"]),
			strconv.Itoa(m.Counts["vacation"]),
			strconv.Itoa(m.Counts["sick"]),
		})
		for st, n := range m.Counts {
			totals[st] += n
		}
	}
	_ = cw.Write([]string{
		"Total",
		strconv.Itoa(totals["home"]),
		strconv.Itoa(totals["office"]),
		strconv.Itoa(totals["vacation"]),
		strconv.Itoa(totals["sick"]),
	})
	cw.Flush()
}

// serveTemplateCSV serves the CSV template for bulk imports (see docs/api.md).
func (s *Server) serveTemplateCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="wobin-template.csv"`)
	_, _ = io.WriteString(w, "date,status\n"+time.Now().In(s.cfg.Location).Format("2006-01-02")+",home\n")
}
