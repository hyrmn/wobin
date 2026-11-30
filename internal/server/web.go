package server

import (
	"bytes"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"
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
	Date    string // ISO YYYY-MM-DD, "" for padding cells
	Status  string // client.Status slug, "" when unset
	DayNum  int
	Weekend bool
	Today   bool
	Outside bool // padding cell outside the month
}

// MonthView is the data for the calendar page and its grid partial.
type MonthView struct {
	Label        string // "November 2026"
	Prev         string // "YYYY-MM" of previous month
	Next         string // "YYYY-MM" of next month
	Current      string // "YYYY-MM"
	Weeks        [][]DayCell
	Counts       map[string]int // per-status totals for the month (Wave 2 fills this)
	SelectedDate string
}

// buildMonth renders the Monday-first grid for the month containing t.
// Wave 2 (backend) fills statuses and counts from the database.
func buildMonth(t time.Time) MonthView {
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
	offset := (int(first.Weekday()) + 6) % 7 // Monday = 0

	var cells []DayCell
	for i := 0; i < offset; i++ {
		cells = append(cells, DayCell{Outside: true})
	}
	now := time.Now()
	daysInMonth := time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.Local).Day()
	for d := 1; d <= daysInMonth; d++ {
		date := time.Date(t.Year(), t.Month(), d, 0, 0, 0, 0, time.Local)
		wd := (int(date.Weekday()) + 6) % 7
		cells = append(cells, DayCell{
			Date:    date.Format("2006-01-02"),
			DayNum:  d,
			Weekend: wd >= 5,
			Today:   date.Format("2006-01-02") == now.Format("2006-01-02"),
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

func monthFromParam(r *http.Request) time.Time {
	if v := r.URL.Query().Get("month"); len(v) == 7 {
		if t, err := time.Parse("2006-01", v); err == nil {
			return t
		}
	}
	return time.Now()
}

func yearFromParam(r *http.Request) int {
	if v := r.URL.Query().Get("year"); v != "" {
		if y, err := strconv.Atoi(v); err == nil && y >= 1970 && y <= 2200 {
			return y
		}
	}
	return time.Now().Year()
}

// ---------------------------------------------------------------------------
// Page handlers (stubs; Wave 2 wires data and auth flows)

func (s *Server) pageLogin(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "login", nil)
}

func (s *Server) pageRegister(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.RegistrationOpen {
		http.NotFound(w, r)
		return
	}
	s.render(w, r, "register", nil)
}

func (s *Server) pageCalendar(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "calendar", buildMonth(monthFromParam(r)))
}

func (s *Server) pageBulk(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "bulk", struct{ Today string }{time.Now().Format("2006-01-02")})
}

func (s *Server) pageSettings(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "settings", nil)
}

func (s *Server) pageReport(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "report", struct{ Year int }{yearFromParam(r)})
}

// serveTemplateCSV serves the CSV template for bulk imports (see docs/api.md).
func (s *Server) serveTemplateCSV(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="wobin-template.csv"`)
	_, _ = io.WriteString(w, "date,status\n# one row per day; status: home | office | vacation | sick\n")
}

func (s *Server) notImplementedPOST(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "implemented in Wave 2", http.StatusNotImplemented)
}

func (s *Server) notImplementedGET(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "implemented in Wave 2", http.StatusNotImplemented)
}
