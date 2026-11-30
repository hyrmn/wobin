using Spectre.Console;
using Spectre.Console.Cli;

namespace Wobin.Cli;

internal static class Program
{
    private static int Main(string[] args)
    {
        var app = new CommandApp();
        app.Configure(config =>
        {
            config.PropagateExceptions(); // we render errors ourselves in Main
            config.SetApplicationName("wobin");
            config.SetApplicationVersion(typeof(Program).Assembly.GetName().Version?.ToString(3) ?? "1.0.0");
            config.AddCommand<ConfigCommand>("config")
                .WithDescription("save the API URL and personal access token");
            config.AddCommand<WhoamiCommand>("whoami")
                .WithDescription("check the configured token against the server");
            config.AddCommand<SetCommand>("set")
                .WithDescription("record where you work on a day (overwrites any previous entry)");
            config.AddCommand<MonthCommand>("month")
                .WithDescription("print a colorized Monday-first month grid");
            config.AddCommand<YearCommand>("year")
                .WithDescription("print a per-month summary table plus the home-day total");
            config.AddCommand<RangeCommand>("range")
                .WithDescription("apply one status to every day from --from to --to (weekends skipped by default)");
            config.AddCommand<BulkCommand>("bulk")
                .WithDescription("import a date,status CSV via the bulk endpoint");
        });
        try
        {
            return app.Run(args);
        }
        catch (CliException e)
        {
            Console.Error.WriteLine(e.Message);
            return 1;
        }
        catch (Exception e)
        {
            // network failures, malformed JSON, unexpected bugs: no stack trace spam
            Console.Error.WriteLine($"error: {e.Message}");
            return 1;
        }
    }
}
