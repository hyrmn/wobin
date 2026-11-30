namespace Wobin.Cli;

/// <summary>Error a command reports to the user as a plain message (exit 1),
/// with no stack trace. Used instead of Spectre's exception types: Spectre
/// 0.57.2 removed the old CommandException and the surface of its replacements
/// is an internal detail we avoid depending on.</summary>
public sealed class CliException : Exception
{
    public CliException(string message) : base(message) { }
}
