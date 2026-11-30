using System.Text.Json;
using System.Text.Json.Serialization;

namespace Wobin.Cli;

/// <summary>Persisted CLI configuration: {url, token} (docs/decisions.md D-14).</summary>
public sealed class WobinConfigFile
{
    [JsonPropertyName("url")] public string Url { get; set; } = "";
    [JsonPropertyName("token")] public string Token { get; set; } = "";
}

public static class ConfigStore
{
    private static readonly JsonSerializerOptions JsonOpts = new(JsonSerializerDefaults.Web)
    {
        WriteIndented = true,
    };

    /// <summary>Config file lives at %APPDATA% (or XDG equivalent)/wobin/config.json.</summary>
    public static string ConfigPath() =>
        Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData),
            "wobin", "config.json");

    /// <summary>Loads the saved config; a missing file yields an empty one.</summary>
    public static WobinConfigFile Load()
    {
        var path = ConfigPath();
        if (!File.Exists(path))
        {
            return new WobinConfigFile();
        }

        try
        {
            var cfg = JsonSerializer.Deserialize<WobinConfigFile>(File.ReadAllText(path), JsonOpts);
            return cfg ?? new WobinConfigFile();
        }
        catch (JsonException e)
        {
            throw new CliException($"{path}: {e.Message}");
        }
    }

    /// <summary>Saves the config, creating the directory (0700) and file (0600).</summary>
    public static void Save(WobinConfigFile cfg)
    {
        var path = ConfigPath();
        var dir = Path.GetDirectoryName(path)
                  ?? throw new CliException("cannot determine config directory");
        Directory.CreateDirectory(dir);
        File.WriteAllText(path, JsonSerializer.Serialize(cfg, JsonOpts));
        if (OperatingSystem.IsLinux() || OperatingSystem.IsMacOS())
        {
            // 0600: the file holds the personal access token.
            File.SetUnixFileMode(path, UnixFileMode.UserRead | UnixFileMode.UserWrite);
        }
    }

    /// <summary>Merges the saved config with WOBIN_URL/WOBIN_TOKEN env overrides
    /// (env wins). Throws CommandException when neither yields a full config.</summary>
    public static (string Url, string Token) Resolve()
    {
        var cfg = Load();
        var url = cfg.Url;
        var token = cfg.Token;
        if (Environment.GetEnvironmentVariable("WOBIN_URL") is { Length: > 0 } envUrl)
        {
            url = envUrl;
        }
        if (Environment.GetEnvironmentVariable("WOBIN_TOKEN") is { Length: > 0 } envToken)
        {
            token = envToken;
        }
        if (url.Length == 0 || token.Length == 0)
        {
            throw new CliException(
                "no configuration: run `wobin config --url URL --token TOKEN` or set WOBIN_URL and WOBIN_TOKEN");
        }
        return (url, token);
    }

    /// <summary>Builds an ApiClient from the resolved config.</summary>
    public static ApiClient CreateClient()
    {
        var (url, token) = Resolve();
        return ApiClient.Create(url, token);
    }
}
