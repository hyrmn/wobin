using Spectre.Console;
using Spectre.Console.Cli;

namespace Wobin.Cli;

// ---------------------------------------------------------------------------
// wobin config --url URL --token TOKEN

public sealed class ConfigSettings : CommandSettings
{
    [CommandOption("--url")] public string? Url { get; init; }
    [CommandOption("--token")] public string? Token { get; init; }
}

public sealed class ConfigCommand : AsyncCommand<ConfigSettings>
{
    public override Task<int> ExecuteAsync(CommandContext context, ConfigSettings settings, CancellationToken ct)
    {
        var cfg = ConfigStore.Load();
        if (!string.IsNullOrEmpty(settings.Url))
        {
            cfg.Url = settings.Url;
        }
        if (string.IsNullOrEmpty(settings.Token) && cfg.Token.Length == 0)
        {
            // Prefer stdin over argv: tokens in process arguments leak via
            // process listings and shell history. Env (WOBIN_TOKEN) is safe too.
            System.Console.Error.Write("Personal access token: ");
            var line = System.Console.ReadLine();
            if (string.IsNullOrWhiteSpace(line))
            {
                throw new CliException("no token given: pass --token, WOBIN_TOKEN, or type it on stdin");
            }
            settings = new ConfigSettings { Url = settings.Url, Token = line.Trim() };
        }
        if (!string.IsNullOrEmpty(settings.Token))
        {
            cfg.Token = settings.Token;
        }
        if (cfg.Url.Length == 0 || cfg.Token.Length == 0)
        {
            throw new CliException("both --url and --token are needed the first time");
        }
        ConfigStore.Save(cfg);
        AnsiConsole.MarkupLineInterpolated($"saved configuration to {ConfigStore.ConfigPath()}");
        return Task.FromResult(0);
    }
}

// ---------------------------------------------------------------------------
// wobin whoami

public sealed class WhoamiCommand : AsyncCommand<EmptyCommandSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, EmptyCommandSettings settings, CancellationToken ct)
    {
        var c = ConfigStore.CreateClient();
        var u = await c.WhoamiAsync(ct);
        var name = u.Name.Length > 0 ? $"  ({u.Name})" : "";
        AnsiConsole.MarkupLineInterpolated($"id {u.Id}  {u.Email}{name}");
        return 0;
    }
}

// ---------------------------------------------------------------------------
// wobin set <date|today> <home|office|vacation|sick>

public sealed class SetSettings : CommandSettings
{
    [CommandArgument(0, "<date|today>")] public string Date { get; init; } = "";
    [CommandArgument(1, "<home|office|vacation|sick>")] public string Status { get; init; } = "";
}

public sealed class SetCommand : AsyncCommand<SetSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, SetSettings settings, CancellationToken ct)
    {
        var date = Dates.ResolveDateArg(settings.Date);
        var status = Statuses.Parse(settings.Status);
        if (!Statuses.IsValid(status))
        {
            throw new CliException(
                $"unknown status \"{settings.Status}\" (want home|office|vacation|sick)");
        }
        var c = ConfigStore.CreateClient();
        await c.SetAsync(date, status, ct);
        AnsiConsole.MarkupLineInterpolated($"{date}: {status}");
        return 0;
    }
}

// ---------------------------------------------------------------------------
// wobin month [YYYY-MM]

public sealed class MonthSettings : CommandSettings
{
    [CommandArgument(0, "[YYYY-MM]")] public string? Month { get; init; }
}

public sealed class MonthCommand : AsyncCommand<MonthSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, MonthSettings settings, CancellationToken ct)
    {
        var t = Dates.ResolveMonthArg(settings.Month);
        var c = ConfigStore.CreateClient();
        var days = await c.ListAsync(
            t.ToString("yyyy-MM-01"),
            Dates.LastDayOfMonth(t).ToString("yyyy-MM-dd"), ct);
        Render.MonthGrid(t, days);
        return 0;
    }
}

// ---------------------------------------------------------------------------
// wobin year [YYYY]

public sealed class YearSettings : CommandSettings
{
    [CommandArgument(0, "[YYYY]")] public string? Year { get; init; }
}

public sealed class YearCommand : AsyncCommand<YearSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, YearSettings settings, CancellationToken ct)
    {
        var year = Dates.ResolveYearArg(settings.Year);
        var c = ConfigStore.CreateClient();
        var days = await c.ListAsync($"{year}-01-01", $"{year}-12-31", ct);
        Render.YearTable(year, days);
        return 0;
    }
}

// ---------------------------------------------------------------------------
// wobin range --from D --to D --status S [--include-weekends]

public sealed class RangeSettings : CommandSettings
{
    [CommandOption("--from")] public string From { get; init; } = "";
    [CommandOption("--to")] public string To { get; init; } = "";
    [CommandOption("--status")] public string Status { get; init; } = "vacation";
    [CommandOption("--include-weekends")] public bool IncludeWeekends { get; init; }
}

public sealed class RangeCommand : AsyncCommand<RangeSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, RangeSettings settings, CancellationToken ct)
    {
        var status = Statuses.Parse(settings.Status);
        if (!Statuses.IsValid(status))
        {
            throw new CliException(
                $"unknown status \"{settings.Status}\" (want home|office|vacation|sick)");
        }
        var from = Dates.ResolveDateArg(settings.From);
        var to = Dates.ResolveDateArg(settings.To);
        if (string.CompareOrdinal(from, to) > 0)
        {
            throw new CliException("--from is after --to");
        }
        var c = ConfigStore.CreateClient();
        var res = await c.BulkAsync(new BulkRequest
        {
            Ranges =
            [
                new RangeSpec { From = from, To = to, Status = status, IncludeWeekends = settings.IncludeWeekends },
            ],
        }, ct);
        AnsiConsole.MarkupLineInterpolated(
            $"applied {res.Applied} day(s), skipped {res.Skipped} weekend day(s)");
        return 0;
    }
}

// ---------------------------------------------------------------------------
// wobin bulk --file FILE.csv

public sealed class BulkSettings : CommandSettings
{
    [CommandOption("--file")] public string File { get; init; } = "";
}

public sealed class BulkCommand : AsyncCommand<BulkSettings>
{
    public override async Task<int> ExecuteAsync(CommandContext context, BulkSettings settings, CancellationToken ct)
    {
        List<DayEntry> days;
        List<string> errors;
        try
        {
            (days, errors) = Csv.ReadDays(settings.File);
        }
        catch (Exception e) when (e is FileNotFoundException or DirectoryNotFoundException or IOException)
        {
            throw new CliException($"cannot open {settings.File}: {e.Message}");
        }
        if (errors.Count > 0)
        {
            foreach (var e in errors)
            {
                AnsiConsole.MarkupLineInterpolated($"[red]{e}[/]");
            }
            throw new CliException("fix the CSV rows above and retry (nothing was sent)");
        }
        if (days.Count == 0)
        {
            throw new CliException($"{settings.File}: no date,status rows found");
        }
        var c = ConfigStore.CreateClient();
        var res = await c.BulkAsync(new BulkRequest { Days = days }, ct);
        AnsiConsole.MarkupLineInterpolated(
            $"applied {res.Applied} day(s), skipped {res.Skipped} weekend day(s)");
        return 0;
    }
}
