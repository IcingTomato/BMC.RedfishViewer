using System.Net;
using System.Text.Json.Nodes;

namespace NVL72_RedfishViewer.Models;

public sealed class ConnectionSettings
{
    public string Scheme { get; set; } = "https";
    public int Port { get; set; } = 443;
    public double TimeoutSeconds { get; set; } = 15;
    public int Retries { get; set; } = 2;
    public int Workers { get; set; } = 4;
    public bool Insecure { get; set; }
    public string? CaFilePath { get; set; }
    public string UserName { get; set; } = "admin";
    public string Password { get; set; } = "";

    public ConnectionSettings Clone() => (ConnectionSettings)MemberwiseClone();
}

public sealed class RedfishError : Exception
{
    public RedfishError(string message, string? url = null, HttpStatusCode? status = null, Exception? inner = null)
        : base(message, inner)
    {
        Url = url;
        Status = status;
    }

    public string? Url { get; }
    public HttpStatusCode? Status { get; }

    public override string ToString()
    {
        var prefix = Status is null ? "" : $"HTTP {(int)Status.Value} ";
        var target = string.IsNullOrEmpty(Url) ? "" : $" [{Url}]";
        return $"{prefix}{Message}{target}";
    }
}

public sealed class RedfishResource
{
    public required string Url { get; init; }
    public required HttpStatusCode Status { get; init; }
    public required IReadOnlyDictionary<string, string> Headers { get; init; }
    public JsonNode? Data { get; init; }
    public string Text { get; init; } = "";
    public string ContentType { get; init; } = "";

    public string Header(string name) =>
        Headers.FirstOrDefault(pair => string.Equals(pair.Key, name, StringComparison.OrdinalIgnoreCase)).Value ?? "";
}

public sealed record RedfishMember(string Url, JsonNode? Data);
public sealed record OwnerResource(string Kind, string Url, JsonNode? Data)
{
    public string Name => Services.RedfishJson.ResourceName(Data, Url);
}

public sealed class LogService
{
    public required string Owner { get; init; }
    public required string Url { get; init; }
    public required JsonNode? Data { get; init; }
    public string Name => Services.RedfishJson.ResourceName(Data, Url);
    public string DisplayName => $"{Owner}/{Name}";
}

public sealed class LogRecord
{
    public required LogService Service { get; init; }
    public required string Url { get; init; }
    public required JsonNode? Data { get; init; }
    public string Timestamp => Services.RedfishJson.EntryTimestamp(Data);
    public string Severity => Services.RedfishJson.ScalarText(Services.RedfishJson.GetProperty(Data, "Severity") ?? "Unknown");
    public string EntryId
    {
        get
        {
            var id = Services.RedfishJson.GetProperty(Data, "Id");
            return id is null ? Services.RedfishJson.ResourceName(Data, Url) : Services.RedfishJson.ScalarText(id);
        }
    }
    public string Message
    {
        get
        {
            var message = Services.RedfishJson.GetProperty(Data, "Message") ?? Services.RedfishJson.GetProperty(Data, "MessageId");
            return message is null ? Services.RedfishJson.SummaryText(Data) : Services.RedfishJson.ScalarText(message);
        }
    }

    public string MessageId => Services.RedfishJson.ScalarText(Services.RedfishJson.GetProperty(Data, "MessageId") ?? "");
    public string Origin => Services.RedfishJson.OriginText(Services.RedfishJson.GetProperty(Data, "OriginOfCondition"));
    public string Resolution => Services.RedfishJson.ScalarText(Services.RedfishJson.GetProperty(Data, "Resolution") ?? "");
    public string RawJson => Services.RedfishJson.RawJson(Data);
}

public sealed record LogQueryResult(IReadOnlyList<LogRecord> Records, IReadOnlyList<string> Errors);

public sealed class LogFilter
{
    public DateTimeOffset? Start { get; init; }
    public DateTimeOffset? End { get; init; }
    public bool EndExclusive { get; init; }
    public DateOnly? ExactDate { get; init; }
    public TimeOnly? Clock { get; init; }
    public bool ClockIncludesSeconds { get; init; } = true;
    public bool IsActive => Start is not null || End is not null || ExactDate is not null || Clock is not null;

    public bool Matches(string? value)
    {
        if (!IsActive)
            return true;
        var moment = Services.RedfishJson.ParseLogDateTime(value);
        if (moment is null)
            return false;
        var local = moment.Value;
        if (ExactDate is not null && DateOnly.FromDateTime(local.DateTime) != ExactDate.Value)
            return false;
        if (Clock is not null)
        {
            var clock = Clock.Value;
            if (local.Hour != clock.Hour || local.Minute != clock.Minute)
                return false;
            if (ClockIncludesSeconds && local.Second != clock.Second)
                return false;
        }
        if (Start is not null && local < Start.Value)
            return false;
        if (End is not null && (EndExclusive ? local >= End.Value : local > End.Value))
            return false;
        return true;
    }
}

public sealed record ComponentItem(string Url, JsonNode? Data)
{
    public bool IsGpuDram =>
        Url.Contains("/Systems/HGX_Baseboard_0/Memory/GPU_", StringComparison.OrdinalIgnoreCase) ||
        ($"{Services.RedfishJson.GetString(Data, "Id")} {Services.RedfishJson.GetString(Data, "Name")}"
            .Contains("GPU", StringComparison.OrdinalIgnoreCase) &&
         $"{Services.RedfishJson.GetString(Data, "Id")} {Services.RedfishJson.GetString(Data, "Name")}"
            .Contains("DRAM", StringComparison.OrdinalIgnoreCase));

    public string KindLabel => IsGpuDram ? "GPU Memory" : "";
    public string Name => IsGpuDram ? $"{KindLabel} · {Services.RedfishJson.ResourceName(Data, Url)}" : Services.RedfishJson.ResourceName(Data, Url);
    public string Summary => IsGpuDram && Metrics is not null ? Services.RedfishJson.SummaryText(Metrics) : Services.RedfishJson.SummaryText(Data);
    public IReadOnlyList<PropertyRow> Properties => Services.RedfishJson.SummaryPairs(Data);
    public IReadOnlyList<PropertyRow> AllProperties => Services.RedfishJson.Flatten(Data);
    public string RawJson => Services.RedfishJson.RawJson(Data);
    public JsonNode? Metrics { get; set; }
    public IReadOnlyList<PropertyRow> MetricsProperties => Services.RedfishJson.Flatten(Metrics);
    public string MetricsJson => Services.RedfishJson.RawJson(Metrics);
}

public sealed record ComponentResult(string Key, IReadOnlyList<ComponentItem> Items, IReadOnlyList<string> Errors);

public sealed record PropertyRow(string Name, string Value);

public sealed record CredentialRecord(string Host, string UserName, string Password, int LineNumber);

public sealed record CollectionProgress(int Count, int PageCount, string Url);
public sealed record LogProgress(string ServiceName, int Count);
public sealed record ConnectionProgress(int Completed, int Total, string Host);
