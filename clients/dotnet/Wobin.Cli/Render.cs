using System.Globalization;
using Spectre.Console;
using Spectre.Console.Cli;

namespace Wobin.Cli;

/// <summary>Reads a date,status CSV for the bulk command (docs/api.md CSV contract).</summary>
public static class Csv
{
    /// <summary>Parses the file into API days, collecting per-row errors.
    /// A literal "date,status" header row is skipped so downloaded templates
    /// round-trip; anything else must be a valid data row.</summary>
    public static (List<DayEntry> Days, List<string> Errors) ReadDays(string path)
    {
        var days = new List<DayEntry>();
        var errors = new List<string>();
        var lines = File.ReadLines(path);
        var line = 0;
        foreach (var raw in lines)
        {
            line++;
            if (line == 1 && raw.TrimStart().StartsWith("date,", StringComparison.OrdinalIgnoreCase))
            {
                continue; // header
            }
            if (raw.Trim().Length == 0)
            {
                continue;
            }
            var cols = raw.Split(',');
            if (cols.Length != 2)
            {
                errors.Add($"row {line}: want 2 columns (date,status), got {cols.Length}");
                continue;
            }
            var date = cols[0].Trim();
            var status = Statuses.Parse(cols[1]);
            if (!DateOnly.TryParseExact(date, "yyyy-MM-dd", CultureInfo.InvariantCulture,
                    DateTimeStyles.None, out var d)
                || d.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture) != date)
            {
                errors.Add($"row {line}: invalid date \"{date}\"");
                continue;
            }
            if (!Statuses.IsValid(status))
            {
                errors.Add($"row {line}: unknown status \"{cols[1].Trim()}\"");
                continue;
            }
            days.Add(new DayEntry { Date = date, Status = status });
        }
        return (days, errors);
    }
}

/// <summary>Spectre rendering for month and year output (mirrors Go render.go).</summary>
public static class Render
{
    /// <summary>Monday-first month grid: day number plus a status letter
    /// (H/O/V/S), colored per status; grey weekends, "-" when unset.</summary>
    public static void MonthGrid(DateOnly month, List<DayEntry> days)
    {
        var byDate = days.ToDictionary(d => d.Date, d => d.Status);
        AnsiConsole.WriteLine(month.ToString("MMMM yyyy", CultureInfo.InvariantCulture));

        AnsiConsole.WriteLine("Mo  Tu  We  Th  Fr  Sa  Su");

        var offset = ((int)new DateOnly(month.Year, month.Month, 1).DayOfWeek + 6) % 7; // Monday = 0
        var lastDay = DateTime.DaysInMonth(month.Year, month.Month);
        var row = new List<string>();
        for (var i = 0; i < offset; i++)
        {
            row.Add("    ");
        }
        for (var d = 1; d <= lastDay; d++)
        {
            var date = new DateOnly(month.Year, month.Month, d);
            var iso = date.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);
            row.Add(Cell(date, byDate.TryGetValue(iso, out var st) ? st : ""));
            if (row.Count == 7)
            {
                AnsiConsole.MarkupLine(string.Join(string.Empty, row));
                row.Clear();
            }
        }
        if (row.Count > 0)
        {
            while (row.Count < 7)
            {
                row.Add("    ");
            }
            AnsiConsole.MarkupLine(string.Join(string.Empty, row));
        }

        // Legend with counts (unset weekdays counted separately).
        var counts = new Dictionary<string, int>();
        var unset = 0;
        foreach (var d in days)
        {
            counts[d.Status] = counts.GetValueOrDefault(d.Status) + 1;
        }
        for (var d = 1; d <= lastDay; d++)
        {
            var date = new DateOnly(month.Year, month.Month, d);
            if (date.DayOfWeek is DayOfWeek.Saturday or DayOfWeek.Sunday)
            {
                continue;
            }
            if (!byDate.ContainsKey(date.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture)))
            {
                unset++;
            }
        }
        var legend = string.Join("  ", Statuses.All
            .Select(s => $"[{Statuses.Color(s)}]{Statuses.Letter(s)}[/] {s} {counts.GetValueOrDefault(s)}"));
        AnsiConsole.MarkupLine(legend + $"  [white]-[/] unset {unset}");
    }

    private static string Cell(DateOnly date, string status)
    {
        var day = date.Day.ToString("d2", CultureInfo.InvariantCulture);
        if (date.DayOfWeek is DayOfWeek.Saturday or DayOfWeek.Sunday)
        {
            return $"[grey]{day}·-[/]  ";
        }
        if (status.Length == 0)
        {
            return $"{day}·-  ";
        }
        return $"[{Statuses.Color(status)}]{day}·{Statuses.Letter(status)}[/]  ";
    }

    /// <summary>Per-month summary table plus the home-day total.</summary>
    public static void YearTable(int year, List<DayEntry> days)
    {
        var months = new int[12, 4];
        foreach (var d in days)
        {
            if (!DateOnly.TryParseExact(d.Date, "yyyy-MM-dd", CultureInfo.InvariantCulture,
                    DateTimeStyles.None, out var date) || date.Year != year)
            {
                continue;
            }
            var idx = Array.IndexOf(Statuses.All, Statuses.Parse(d.Status));
            if (idx >= 0)
            {
                months[date.Month - 1, idx]++;
            }
        }

        var table = new Table().Border(TableBorder.Rounded);
        table.AddColumn("Month");
        table.AddColumn("Home");
        table.AddColumn("Office");
        table.AddColumn("Vacation");
        table.AddColumn("Sick");
        var homeTotal = 0;
        for (var m = 1; m <= 12; m++)
        {
            homeTotal += months[m - 1, 0];
            table.AddRow(
                new DateOnly(year, m, 1).ToString("MMMM", CultureInfo.InvariantCulture),
                months[m - 1, 0].ToString(), months[m - 1, 1].ToString(),
                months[m - 1, 2].ToString(), months[m - 1, 3].ToString());
        }
        AnsiConsole.Write(table);
        AnsiConsole.MarkupLineInterpolated($"\nHome days in {year}: [blue]{homeTotal}[/]");
    }
}
