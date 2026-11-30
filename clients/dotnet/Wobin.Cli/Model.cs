using System.Globalization;
using System.Text.RegularExpressions;

namespace Wobin.Cli;

public static partial class Statuses
{
    public static readonly string[] All = ["home", "office", "vacation", "sick"];

    /// <summary>Lower-cases and trims (the CLI normalizes; the API is strict).</summary>
    public static string Parse(string s) => s.Trim().ToLowerInvariant();

    public static bool IsValid(string s) => All.Contains(Parse(s));

    /// <summary>Spectre markup color per status (docs/decisions.md D-14/D-15).</summary>
    public static string Color(string status) => Parse(status) switch
    {
        "home" => "blue",
        "office" => "green",
        "vacation" => "fuchsia",
        "sick" => "yellow",
        _ => "white",
    };

    /// <summary>Status letter shown in month cells: H/O/V/S.</summary>
    public static char Letter(string status) =>
        char.ToUpperInvariant(Parse(status).Length > 0 ? Parse(status)[0] : '-');
}

public static partial class Dates
{
    private static readonly Regex MonthPattern = CompileMonthRegex();

    /// <summary>Accepts "today" (any case) or a strict ISO YYYY-MM-DD date.</summary>
    public static string ResolveDateArg(string arg)
    {
        if (string.Equals(arg, "today", StringComparison.OrdinalIgnoreCase))
        {
            return DateOnly.FromDateTime(DateTime.Today).ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);
        }
        if (!DateOnly.TryParseExact(arg, "yyyy-MM-dd", CultureInfo.InvariantCulture,
                DateTimeStyles.None, out var d) || d.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture) != arg)
        {
            throw new CliException($"invalid date \"{arg}\" (want YYYY-MM-DD or 'today')");
        }
        return arg;
    }

    /// <summary>Accepts "" (current month) or YYYY-MM; returns the first day.</summary>
    public static DateOnly ResolveMonthArg(string? arg)
    {
        if (string.IsNullOrEmpty(arg))
        {
            var today = DateOnly.FromDateTime(DateTime.Today);
            return new DateOnly(today.Year, today.Month, 1);
        }
        var m = MonthPattern.Match(arg);
        if (!m.Success || !int.TryParse(m.Groups[1].Value, out var year)
            || !int.TryParse(m.Groups[2].Value, out var month) || month is < 1 or > 12)
        {
            throw new CliException($"invalid month \"{arg}\" (want YYYY-MM)");
        }
        return new DateOnly(year, month, 1);
    }

    /// <summary>Accepts "" (current year) or a sane 1970..2200 year.</summary>
    public static int ResolveYearArg(string? arg)
    {
        if (string.IsNullOrEmpty(arg))
        {
            return DateTime.Today.Year;
        }
        if (!int.TryParse(arg, out var y) || y is < 1970 or > 2200)
        {
            throw new CliException($"invalid year \"{arg}\"");
        }
        return y;
    }

    public static DateOnly LastDayOfMonth(DateOnly t) =>
        new(t.Year, t.Month, DateTime.DaysInMonth(t.Year, t.Month));

    [GeneratedRegex(@"^(\d{4})-(\d{2})$", RegexOptions.Compiled)]
    private static partial Regex CompileMonthRegex();
}
