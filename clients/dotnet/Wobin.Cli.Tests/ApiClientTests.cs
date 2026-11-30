using System.Net;
using System.Text;
using Wobin.Cli;

namespace Wobin.Cli.Tests;

/// <summary>Fakes the server: records the last request (method, path+query,
/// auth header, body) and replies with a canned response.</summary>
public sealed class FakeHandler : DelegatingHandler
{
    public HttpMethod? LastMethod { get; private set; }
    public string? LastPathAndQuery { get; private set; }
    public string? LastAuthHeader { get; private set; }
    public string? LastBody { get; private set; }

    public HttpStatusCode RespondStatus { get; set; } = HttpStatusCode.NoContent;
    public string? RespondBody { get; set; }

    public FakeHandler()
    {
        InnerHandler = new HttpClientHandler();
    }

    protected override async Task<HttpResponseMessage> SendAsync(
        HttpRequestMessage request, CancellationToken ct)
    {
        LastMethod = request.Method;
        LastPathAndQuery = request.RequestUri?.PathAndQuery;
        LastAuthHeader = request.Headers.Authorization?.ToString();
        if (request.Content is not null)
        {
            LastBody = await request.Content.ReadAsStringAsync(ct);
        }

        var res = new HttpResponseMessage(RespondStatus);
        if (RespondBody is not null)
        {
            res.Content = new StringContent(RespondBody, Encoding.UTF8, "application/json");
        }
        return res;
    }
}

public sealed class ApiClientTests
{
    private const string BaseUrl = "https://wobin.test";
    private const string Token = "wobin_testtoken";

    private static ApiClient NewClient(FakeHandler handler) =>
        ApiClient.Create(BaseUrl, Token, handler);

    [Fact]
    public async Task Set_SendsPutWithStatusBody()
    {
        var handler = new FakeHandler();
        var client = NewClient(handler);

        await client.SetAsync("2026-11-30", "home");

        Assert.Equal(HttpMethod.Put, handler.LastMethod);
        Assert.Equal("/api/v1/days/2026-11-30", handler.LastPathAndQuery);
        Assert.Equal($"Bearer {Token}", handler.LastAuthHeader);
        Assert.Equal("""{"status":"home"}""", handler.LastBody);
    }

    [Fact]
    public async Task List_SendsGetWithFromAndTo()
    {
        var handler = new FakeHandler
        {
            RespondStatus = HttpStatusCode.OK,
            RespondBody = """{"days":[{"date":"2026-11-02","status":"office"}]}""",
        };
        var client = NewClient(handler);

        var days = await client.ListAsync("2026-11-01", "2026-11-30");

        Assert.Equal(HttpMethod.Get, handler.LastMethod);
        Assert.Equal("/api/v1/days?from=2026-11-01&to=2026-11-30", handler.LastPathAndQuery);
        Assert.Equal($"Bearer {Token}", handler.LastAuthHeader);
        var day = Assert.Single(days);
        Assert.Equal("2026-11-02", day.Date);
        Assert.Equal("office", day.Status);
    }

    [Fact]
    public async Task Bulk_WithRanges_SendsRangesArray()
    {
        var handler = new FakeHandler
        {
            RespondStatus = HttpStatusCode.OK,
            RespondBody = """{"applied":10,"skipped":4}""",
        };
        var client = NewClient(handler);

        var res = await client.BulkAsync(new BulkRequest
        {
            Ranges =
            [
                new RangeSpec
                {
                    From = "2026-12-21", To = "2027-01-06",
                    Status = "vacation", IncludeWeekends = false,
                },
            ],
        });

        Assert.Equal(HttpMethod.Post, handler.LastMethod);
        Assert.Equal("/api/v1/days/bulk", handler.LastPathAndQuery);
        Assert.Equal(
            """{"ranges":[{"from":"2026-12-21","to":"2027-01-06","status":"vacation","includeWeekends":false}]}""",
            handler.LastBody);
        Assert.Equal(10, res.Applied);
        Assert.Equal(4, res.Skipped);
    }

    [Fact]
    public async Task Bulk_WithDays_SendsDaysArray()
    {
        var handler = new FakeHandler
        {
            RespondStatus = HttpStatusCode.OK,
            RespondBody = """{"applied":2,"skipped":0}""",
        };
        var client = NewClient(handler);

        var res = await client.BulkAsync(new BulkRequest
        {
            Days =
            [
                new DayEntry { Date = "2026-11-30", Status = "home" },
                new DayEntry { Date = "2026-12-01", Status = "sick" },
            ],
        });

        Assert.Equal("/api/v1/days/bulk", handler.LastPathAndQuery);
        Assert.Equal(
            """{"days":[{"date":"2026-11-30","status":"home"},{"date":"2026-12-01","status":"sick"}]}""",
            handler.LastBody);
        Assert.Equal(2, res.Applied);
    }

    [Fact]
    public async Task Whoami_SendsGetMeAndParsesUser()
    {
        var handler = new FakeHandler
        {
            RespondStatus = HttpStatusCode.OK,
            RespondBody = """{"id":1,"email":"dev@wobin.local","name":"Dev"}""",
        };
        var client = NewClient(handler);

        var u = await client.WhoamiAsync();

        Assert.Equal(HttpMethod.Get, handler.LastMethod);
        Assert.Equal("/api/v1/me", handler.LastPathAndQuery);
        Assert.Equal($"Bearer {Token}", handler.LastAuthHeader);
        Assert.Equal(1, u.Id);
        Assert.Equal("dev@wobin.local", u.Email);
        Assert.Equal("Dev", u.Name);
    }

    [Fact]
    public async Task AuthError_ParsesIntoApiExceptionWithCodeAuth()
    {
        var handler = new FakeHandler
        {
            RespondStatus = HttpStatusCode.Unauthorized,
            RespondBody = """{"error":{"code":"auth","message":"invalid or missing token"}}""",
        };
        var client = NewClient(handler);

        var ex = await Assert.ThrowsAsync<ApiException>(() => client.WhoamiAsync());

        Assert.Equal("auth", ex.Code);
        Assert.Equal("invalid or missing token", ex.ApiMessage);
        Assert.Equal(401, ex.StatusCode);
    }
}
