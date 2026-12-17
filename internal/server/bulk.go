package server

import (
	"bufio"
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

// maxCSVLineSize bounds a single physical CSV line (DoS guard for the
// line-oriented reader below).
const maxCSVLineSize = 1 << 20 // 1 MiB per line

// parseBulkCSV reads a date,status CSV into a BulkRequest. It skips blank
// lines, '#' comments, and a leading "date,status" header row; every invalid
// row becomes an error string "row N: …" where N is the PHYSICAL line number
// (blank lines and comments included, matching docs/followup.md). Every row
// is validated and reported even when others fail, so the caller can show all
// problems at once; if errs is non-empty the caller must not apply anything.
//
// The file is parsed line by line (not with one csv.Reader over the whole
// stream): encoding/csv's FieldsPerRecord would abort the parse on the first
// wrong-field-count row, and its record stream cannot report physical line
// numbers. date,status files never contain quoted multi-line fields, so
// per-line parsing loses nothing and keeps row numbers exact.
func parseBulkCSV(r io.Reader) (req client.BulkRequest, errs []string) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxCSVLineSize)

	line := 0
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue // blank line
		}
		if strings.HasPrefix(text, "#") {
			continue // comment
		}
		if len(errs) >= maxBulkErrors {
			errs = append(errs, "too many errors; aborting")
			return req, errs
		}
		if line == 1 && strings.EqualFold(strings.ReplaceAll(text, " ", ""), "date,status") {
			continue // header
		}

		rec, err := csv.NewReader(strings.NewReader(text)).Read()
		if err != nil {
			errs = append(errs, fmt.Sprintf("row %d: malformed CSV (%v)", line, err))
			continue
		}
		if len(rec) != 2 {
			errs = append(errs, fmt.Sprintf("row %d: want 2 columns (date,status), got %d", line, len(rec)))
			continue
		}
		date := strings.TrimSpace(rec[0])
		status := client.ParseStatus(rec[1])
		if !validISODate(date) {
			errs = append(errs, fmt.Sprintf("row %d: invalid date %q (want YYYY-MM-DD)", line, date))
			continue
		}
		if !status.Valid() {
			errs = append(errs, fmt.Sprintf("row %d: unknown status %q", line, strings.TrimSpace(rec[1])))
			continue
		}
		if len(req.Days) >= maxCSVRows {
			errs = append(errs, fmt.Sprintf("CSV exceeds %d rows", maxCSVRows))
			return req, errs
		}
		req.Days = append(req.Days, client.Day{Date: date, Status: status})
	}
	if err := sc.Err(); err != nil {
		errs = append(errs, fmt.Sprintf("CSV read failed (%v) — a line may exceed %d bytes", err, maxCSVLineSize))
	}
	return req, errs
}
