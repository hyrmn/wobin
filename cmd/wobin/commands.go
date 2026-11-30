package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"wobin/internal/client"
)

// ---------------------------------------------------------------------------
// wobin set <date|today> <status>

func cmdSet() *cobra.Command {
	return &cobra.Command{
		Use:   "set <date|today> <home|office|vacation|sick>",
		Short: "record where you work on a day (overwrites any previous entry)",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			date, err := resolveDateArg(args[0])
			if err != nil {
				return err
			}
			status := client.ParseStatus(args[1]) // CLI normalizes; the API is strict
			if !status.Valid() {
				return fmt.Errorf("unknown status %q (want home|office|vacation|sick)", args[1])
			}
			c, err := mustClient()
			if err != nil {
				return err
			}
			if err := c.Set(date, status); err != nil {
				return err
			}
			fmt.Printf("%s: %s\n", date, status)
			return nil
		},
	}
}

// resolveDateArg accepts "today" or an ISO date.
func resolveDateArg(arg string) (string, error) {
	if strings.EqualFold(arg, "today") {
		return time.Now().Format("2006-01-02"), nil
	}
	t, err := time.Parse("2006-01-02", arg)
	if err != nil || t.Format("2006-01-02") != arg {
		return "", fmt.Errorf("invalid date %q (want YYYY-MM-DD or 'today')", arg)
	}
	return arg, nil
}

// ---------------------------------------------------------------------------
// wobin month [YYYY-MM]

func cmdMonth() *cobra.Command {
	return &cobra.Command{
		Use:   "month [YYYY-MM]",
		Short: "print a colorized Monday-first month grid",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			month := ""
			if len(args) == 1 {
				month = args[0]
			}
			t, err := resolveMonthArg(month)
			if err != nil {
				return err
			}
			c, err := mustClient()
			if err != nil {
				return err
			}
			from := t.Format("2006-01") + "-01"
			to := lastDayOfMonth(t).Format("2006-01-02")
			days, err := c.List(from, to)
			if err != nil {
				return err
			}
			printMonthGrid(t, days)
			return nil
		},
	}
}

func resolveMonthArg(arg string) (time.Time, error) {
	if arg == "" {
		return time.Now(), nil
	}
	t, err := time.Parse("2006-01", arg)
	if err != nil || t.Format("2006-01") != arg {
		return time.Time{}, fmt.Errorf("invalid month %q (want YYYY-MM)", arg)
	}
	return t, nil
}

func lastDayOfMonth(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, t.Location())
}

// ---------------------------------------------------------------------------
// wobin year [YYYY]

func cmdYear() *cobra.Command {
	return &cobra.Command{
		Use:   "year [YYYY]",
		Short: "print a per-month summary table plus the home-day total",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			year := time.Now().Year()
			if len(args) == 1 {
				y, err := strconv.Atoi(args[0])
				if err != nil || y < 1970 || y > 2200 {
					return fmt.Errorf("invalid year %q", args[0])
				}
				year = y
			}
			c, err := mustClient()
			if err != nil {
				return err
			}
			days, err := c.List(fmt.Sprintf("%d-01-01", year), fmt.Sprintf("%d-12-31", year))
			if err != nil {
				return err
			}
			printYearTable(year, days)
			return nil
		},
	}
}

// ---------------------------------------------------------------------------
// wobin range --from --to --status [--include-weekends]

func cmdRange() *cobra.Command {
	var from, to, status string
	var weekends bool
	cmd := &cobra.Command{
		Use:   "range",
		Short: "apply one status to every day from --from to --to (weekends skipped by default)",
		RunE: func(cmd *cobra.Command, args []string) error {
			st := client.ParseStatus(status)
			if !st.Valid() {
				return fmt.Errorf("unknown status %q (want home|office|vacation|sick)", status)
			}
			for _, d := range []string{from, to} {
				if _, err := resolveDateArg(d); err != nil {
					return err
				}
			}
			if from > to {
				return fmt.Errorf("--from is after --to")
			}
			c, err := mustClient()
			if err != nil {
				return err
			}
			res, err := c.Bulk(client.BulkRequest{
				Ranges: []client.Range{{
					From: from, To: to, Status: st, IncludeWeekends: weekends,
				}},
			})
			if err != nil {
				return err
			}
			fmt.Printf("applied %d day(s), skipped %d weekend day(s)\n", res.Applied, res.Skipped)
			return nil
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "start date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&to, "to", "", "end date (YYYY-MM-DD, inclusive)")
	cmd.Flags().StringVar(&status, "status", "vacation", "home|office|vacation|sick")
	cmd.Flags().BoolVar(&weekends, "include-weekends", false, "also apply to Sat/Sun")
	_ = cmd.MarkFlagRequired("from")
	_ = cmd.MarkFlagRequired("to")
	return cmd
}

// ---------------------------------------------------------------------------
// wobin bulk --file FILE.csv

func cmdBulk() *cobra.Command {
	var file string
	cmd := &cobra.Command{
		Use:   "bulk",
		Short: "import a date,status CSV via the bulk endpoint",
		RunE: func(cmd *cobra.Command, args []string) error {
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			days, errs := readDaysCSV(f)
			if len(errs) > 0 {
				for _, e := range errs {
					fmt.Fprintln(os.Stderr, e)
				}
				return fmt.Errorf("fix the CSV rows above and retry (nothing was sent)")
			}
			c, err := mustClient()
			if err != nil {
				return err
			}
			res, err := c.Bulk(client.BulkRequest{Days: days})
			if err != nil {
				return err
			}
			fmt.Printf("applied %d day(s), skipped %d weekend day(s)\n", res.Applied, res.Skipped)
			return nil
		},
	}
	cmd.Flags().StringVar(&file, "file", "", "CSV file with date,status rows")
	_ = cmd.MarkFlagRequired("file")
	return cmd
}

// readDaysCSV parses a date,status CSV (header row optional) into API days.
func readDaysCSV(r io.Reader) (days []client.Day, errs []string) {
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
		if len(rec) != 2 {
			errs = append(errs, fmt.Sprintf("row %d: want 2 columns (date,status), got %d", line, len(rec)))
			continue
		}
		date := strings.TrimSpace(rec[0])
		status := client.ParseStatus(rec[1])
		t, perr := time.Parse("2006-01-02", date)
		if perr != nil || t.Format("2006-01-02") != date {
			errs = append(errs, fmt.Sprintf("row %d: invalid date %q (want YYYY-MM-DD)", line, date))
			continue
		}
		if !status.Valid() {
			errs = append(errs, fmt.Sprintf("row %d: unknown status %q", line, strings.TrimSpace(rec[1])))
			continue
		}
		days = append(days, client.Day{Date: date, Status: status})
	}
	return days, errs
}
