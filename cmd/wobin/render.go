package main

import (
	"fmt"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"wobin/internal/client"
)

// Minimal ANSI colors (see docs/decisions.md D-15).
const (
	ansiReset   = "\033[0m"
	ansiGrey    = "\033[90m"
	ansiBlue    = "\033[34m"
	ansiGreen   = "\033[32m"
	ansiMagenta = "\033[35m"
	ansiYellow  = "\033[33m"
)

// printMonthGrid prints a Monday-first month grid: one cell per day with the
// day number and a colored status letter (H/O/V/S, "-" when unset, grey
// weekends).
func printMonthGrid(t time.Time, days []client.Day) {
	byDate := map[string]client.Status{}
	for _, d := range days {
		byDate[d.Date] = d.Status
	}

	fmt.Println(t.Format("January 2006"))
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Mo\tTu\tWe\tTh\tFr\tSa\tSu")

	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.Local)
	offset := (int(first.Weekday()) + 6) % 7 // Monday = 0
	lastDay := lastDayOfMonth(t).Day()

	var row []string
	for i := 0; i < offset; i++ {
		row = append(row, "")
	}
	for d := 1; d <= lastDay; d++ {
		date := time.Date(t.Year(), t.Month(), d, 0, 0, 0, 0, time.Local)
		row = append(row, cell(date, byDate[date.Format("2006-01-02")]))
		if len(row) == 7 {
			fmt.Fprintln(w, strings.Join(row, "\t"))
			row = nil
		}
	}
	if len(row) > 0 {
		for len(row) < 7 {
			row = append(row, "")
		}
		fmt.Fprintln(w, strings.Join(row, "\t"))
	}
	w.Flush()
}

// cell renders one calendar cell: "12·H" colored by status.
func cell(date time.Time, status client.Status) string {
	wd := date.Weekday()
	day := fmt.Sprintf("%2d", date.Day())
	if wd == time.Saturday || wd == time.Sunday {
		return ansiGrey + day + "·-" + ansiReset
	}
	if status == "" {
		return day + "·-"
	}
	letter := strings.ToUpper(string(status[0]))
	return statusColor(status) + day + "·" + letter + ansiReset
}

func statusColor(s client.Status) string {
	switch s {
	case client.StatusHome:
		return ansiBlue
	case client.StatusOffice:
		return ansiGreen
	case client.StatusVacation:
		return ansiMagenta
	case client.StatusSick:
		return ansiYellow
	}
	return ""
}

// printYearTable prints the per-month summary plus a home-day total.
func printYearTable(year int, days []client.Day) {
	months := make([]map[client.Status]int, 12)
	for i := range months {
		months[i] = map[client.Status]int{}
	}
	for _, d := range days {
		m, err := time.Parse("2006-01-02", d.Date)
		if err != nil || m.Year() != year {
			continue
		}
		months[int(m.Month())-1][d.Status]++
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "Month\tHome\tOffice\tVacation\tSick")
	homeTotal := 0
	for m := 1; m <= 12; m++ {
		c := months[m-1]
		homeTotal += c[client.StatusHome]
		fmt.Fprintf(w, "%s\t%d\t%d\t%d\t%d\n",
			time.Month(m).String(),
			c[client.StatusHome], c[client.StatusOffice],
			c[client.StatusVacation], c[client.StatusSick])
	}
	w.Flush()
	fmt.Printf("\nHome days in %d: %d\n", year, homeTotal)
}
