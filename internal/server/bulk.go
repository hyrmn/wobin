package server

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"wobin/internal/client"
	"wobin/internal/server/store"
)

const (
	maxBulkDays   = 10000 // total days per bulk request
	maxRangeSpan  = 366   // days per range
	maxCSVRows    = 10000
	maxBulkRanges = 200 // ranges per bulk request (DoS guard)
	maxBulkErrors = 50  // cap on collected per-item errors
)

// validISODate reports whether s is a strict ISO YYYY-MM-DD calendar date
// (time.Parse rejects impossible dates like 2026-02-31).
func validISODate(s string) bool {
	t, err := time.Parse("2006-01-02", s)
	return err == nil && t.Format("2006-01-02") == s
}

// spanDays returns the inclusive day count between two ISO dates
// (from <= to).
func spanDays(from, to string) int {
	f, _ := time.Parse("2006-01-02", from)
	t, _ := time.Parse("2006-01-02", to)
	return int(t.Sub(f).Hours()/24) + 1
}

// expandBulk validates a whole bulk request (explicit days + ranges),
// expands ranges skipping Sat/Sun unless includeWeekends, and de-duplicates
// by date (last write wins). On any validation error it returns the list of
// errors and no days — nothing is applied.
func expandBulk(req client.BulkRequest) (days []store.Day, skipped int, errs []string) {
	// DoS guards: reject oversized inputs before doing any expansion.
	if len(req.Days) > maxBulkDays {
		return nil, 0, []string{fmt.Sprintf("too many explicit days (%d); limit is %d", len(req.Days), maxBulkDays)}
	}
	if len(req.Ranges) > maxBulkRanges {
		return nil, 0, []string{fmt.Sprintf("too many ranges (%d); limit is %d", len(req.Ranges), maxBulkRanges)}
	}

	byDate := map[string]string{}
	order := []string{}
	total := 0

	for i, d := range req.Days {
		if len(errs) >= maxBulkErrors {
			errs = append(errs, "too many errors; aborting")
			return nil, 0, errs
		}
		if !validISODate(d.Date) {
			errs = append(errs, fmt.Sprintf("day %d: invalid date %q (want YYYY-MM-DD)", i+1, d.Date))
			continue
		}
		if !d.Status.Valid() {
			errs = append(errs, fmt.Sprintf("day %d: unknown status %q", i+1, d.Status))
			continue
		}
		total++
		if _, seen := byDate[d.Date]; !seen {
			order = append(order, d.Date)
		}
		byDate[d.Date] = string(d.Status)
	}

	for i, rg := range req.Ranges {
		if !validISODate(rg.From) || !validISODate(rg.To) {
			errs = append(errs, fmt.Sprintf("range %d: invalid dates (want YYYY-MM-DD)", i+1))
			continue
		}
		if rg.From > rg.To {
			errs = append(errs, fmt.Sprintf("range %d: from %s is after to %s", i+1, rg.From, rg.To))
			continue
		}
		if !rg.Status.Valid() {
			errs = append(errs, fmt.Sprintf("range %d: unknown status %q", i+1, rg.Status))
			continue
		}
		from, _ := time.Parse("2006-01-02", rg.From)
		to, _ := time.Parse("2006-01-02", rg.To)
		if to.Sub(from).Hours()/24+1 > maxRangeSpan {
			errs = append(errs, fmt.Sprintf("range %d: span exceeds %d days", i+1, maxRangeSpan))
			continue
		}
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if total > maxBulkDays {
				break // cap reached; the check below reports it
			}
			date := d.Format("2006-01-02")
			if !rg.IncludeWeekends && (d.Weekday() == time.Saturday || d.Weekday() == time.Sunday) {
				skipped++
				continue
			}
			total++
			if _, seen := byDate[date]; !seen {
				order = append(order, date)
			}
			byDate[date] = string(rg.Status)
		}
	}

	if len(errs) > 0 {
		return nil, 0, errs
	}
	if total > maxBulkDays {
		return nil, 0, []string{fmt.Sprintf("bulk request expands to %d days; limit is %d", total, maxBulkDays)}
	}
	if total == 0 {
		return nil, 0, nil
	}

	days = make([]store.Day, 0, len(order))
	for _, date := range order {
		days = append(days, store.Day{Date: date, Status: byDate[date]})
	}
	return days, skipped, nil
}

// parseBulkCSV reads a date,status CSV into a BulkRequest. It skips blank
// lines, '#' comments, and a leading "date,status" header row; every invalid
// row becomes an error string "row N: …". Rows are reported even when others
// fail so the caller can show all problems at once; if errs is non-empty the
// caller must not apply anything.
func parseBulkCSV(r io.Reader) (req client.BulkRequest, errs []string) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = 2
	cr.TrimLeadingSpace = true

	line := 0
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("row %d: malformed CSV (%v)", line+1, err))
			break
		}
		line++
		row := rec
		if len(row) == 0 {
			continue
		}
		joined := strings.ToLower(strings.Join(row, ","))
		if line == 1 && strings.HasPrefix(strings.ReplaceAll(joined, " ", ""), "date,status") {
			continue // header
		}
		if strings.HasPrefix(strings.TrimSpace(row[0]), "#") {
			continue // comment
		}
		if len(row) != 2 {
			errs = append(errs, fmt.Sprintf("row %d: want 2 columns (date,status), got %d", line, len(row)))
			continue
		}
		date := strings.TrimSpace(row[0])
		status := client.ParseStatus(row[1])
		if !validISODate(date) {
			errs = append(errs, fmt.Sprintf("row %d: invalid date %q (want YYYY-MM-DD)", line, date))
			continue
		}
		if !status.Valid() {
			errs = append(errs, fmt.Sprintf("row %d: unknown status %q", line, strings.TrimSpace(row[1])))
			continue
		}
		if len(req.Days) >= maxCSVRows {
			errs = append(errs, fmt.Sprintf("CSV exceeds %d rows", maxCSVRows))
			break
		}
		req.Days = append(req.Days, client.Day{Date: date, Status: status})
	}
	return req, errs
}
