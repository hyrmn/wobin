using System.Net.Http.Headers;
using System.Net.Http.Json;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace Wobin.Cli;

/// <summary>Structured error from the API's error envelope (docs/api.md).</summary>
public sealed class ApiException : Exception
{
    public string Code { get; }
    public string ApiMessage { get; }
    public int StatusCode { get; }

    public ApiException(string code, string message, int statusCode)
        : base(string.IsNullOrEmpty(message) ? code : $"{code}: {message}")
    {
        Code = code;
        ApiMessage = message;
        StatusCode = statusCode;
    }
}

/// <summary>One entry: a date (ISO YYYY-MM-DD) and its status.</summary>
public sealed class DayEntry
{
    [JsonPropertyName("date")] public string Date { get; set; } = "";
    [JsonPropertyName("status")] public string Status { get; set; } = "";
}

/// <summary>Expands to every calendar day from From to To (inclusive).</summary>
public sealed class RangeSpec
{
    [JsonPropertyName("from")] public string From { get; set; } = "";
    [JsonPropertyName("to")] public string To { get; set; } = "";
    [JsonPropertyName("status")] public string Status { get; set; } = "";
    [JsonPropertyName("includeWeekends")] public bool IncludeWeekends { get; set; }
}

/// <summary>Explicit days and/or ranges for POST /api/v1/days/bulk.</summary>
public sealed class BulkRequest
{
    [JsonPropertyName("days"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)]
    public List<DayEntry>? Days { get; set; }

    [JsonPropertyName("ranges"), JsonIgnore(Condition = JsonIgnoreCondition.WhenWritingNull)]
    public List<RangeSpec>? Ranges { get; set; }
}

public sealed class BulkResponse
{
    [JsonPropertyName("applied")] public int Applied { get; set; }
    [JsonPropertyName("skipped")] public int Skipped { get; set; }
}

public sealed class UserView
{
    [JsonPropertyName("id")] public long Id { get; set; }
    [JsonPropertyName("email")] public string Email { get; set; } = "";
    [JsonPropertyName("name")] public string Name { get; set; } = "";
}

public sealed class DayListResponse
{
    [JsonPropertyName("days")] public List<DayEntry> Days { get; set; } = [];
}

/// <summary>Small client for the Wo Bin API v1 (docs/api.md is authoritative).</summary>
public sealed class ApiClient
{
    private static readonly JsonSerializerOptions JsonOpts = new(JsonSerializerDefaults.Web);

    private readonly HttpClient _http;

    private ApiClient(HttpClient http) => _http = http;

    /// <summary>Builds a client over the given base URL and token, with an
    /// optional handler override (used by tests).</summary>
    public static ApiClient Create(string baseUrl, string token, HttpMessageHandler? handler = null)
    {
        var http = new HttpClient(handler ?? new HttpClientHandler())
        {
            BaseAddress = new Uri(baseUrl.TrimEnd('/') + "/"),
            Timeout = TimeSpan.FromSeconds(30),
        };
        http.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Bearer", token);
        return new ApiClient(http);
    }

    /// <summary>Checks the token and returns the account behind it.</summary>
    public async Task<UserView> WhoamiAsync(CancellationToken ct = default)
    {
        return await SendAsync<UserView>(HttpMethod.Get, "api/v1/me", body: null, ct)
               ?? throw new ApiException("internal", "empty response from /api/v1/me", 200);
    }

    /// <summary>Upserts one day (overwrite on repeat); 204 on success.</summary>
    public async Task SetAsync(string date, string status, CancellationToken ct = default)
    {
        await SendAsync<object?>(HttpMethod.Put, $"api/v1/days/{date}", new { status }, ct);
    }

    /// <summary>Returns all entries in [from, to] (ISO dates, inclusive).</summary>
    public async Task<List<DayEntry>> ListAsync(string from, string to, CancellationToken ct = default)
    {
        var res = await SendAsync<DayListResponse>(HttpMethod.Get,
            $"api/v1/days?from={from}&to={to}", body: null, ct);
        return res?.Days ?? [];
    }

    /// <summary>Applies explicit days and/or ranges atomically.</summary>
    public async Task<BulkResponse> BulkAsync(BulkRequest request, CancellationToken ct = default)
    {
        return await SendAsync<BulkResponse>(HttpMethod.Post, "api/v1/days/bulk", request, ct)
               ?? throw new ApiException("internal", "empty response from /api/v1/days/bulk", 200);
    }

    private async Task<T?> SendAsync<T>(HttpMethod method, string pathAndQuery, object? body,
        CancellationToken ct)
    {
        using var req = new HttpRequestMessage(method, pathAndQuery);
        if (body is not null)
        {
            req.Content = JsonContent.Create(body, options: JsonOpts);
        }

        using var res = await _http.SendAsync(req, ct);
        if (!res.IsSuccessStatusCode)
        {
            throw await ParseErrorAsync(res, ct);
        }

        if (typeof(T) == typeof(object) || res.Content is null)
        {
            return default; // 204 or "no body expected"
        }

        var stream = await res.Content.ReadAsStreamAsync(ct);
        if (stream.CanSeek && stream.Length == 0)
        {
            return default;
        }

        try
        {
            return await JsonSerializer.DeserializeAsync<T>(stream, JsonOpts, ct);
        }
        catch (JsonException e)
        {
            throw new ApiException("internal", $"decode response: {e.Message}", (int)res.StatusCode);
        }
    }

    private static async Task<ApiException> ParseErrorAsync(HttpResponseMessage res, CancellationToken ct)
    {
        var code = "http";
        var message = ((int)res.StatusCode).ToString();
        try
        {
            if (res.Content is not null)
            {
                var env = await JsonSerializer.DeserializeAsync<ErrorEnvelope>(
                    await res.Content.ReadAsStreamAsync(ct), JsonOpts, ct);
                if (!string.IsNullOrEmpty(env?.Error?.Code))
                {
                    code = env.Error.Code;
                    message = env.Error.Message;
                }
            }
        }
        catch (JsonException)
        {
            // non-JSON body: fall through with the generic http error
        }

        return new ApiException(code, message, (int)res.StatusCode);
    }

    private sealed class ErrorEnvelope
    {
        [JsonPropertyName("error")] public ErrorBody? Error { get; set; }
    }

    private sealed class ErrorBody
    {
        [JsonPropertyName("code")] public string Code { get; set; } = "";
        [JsonPropertyName("message")] public string Message { get; set; } = "";
    }
}
