using System.Collections.Concurrent;
using System.Net;
using System.Net.Http.Headers;
using System.Net.Security;
using System.Security.Cryptography.X509Certificates;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public sealed class RedfishClient : IDisposable
{
    public const int MaxBodyBytes = 16 * 1024 * 1024;
    private static readonly HttpStatusCode[] TransientStatuses =
    [
        HttpStatusCode.TooManyRequests, HttpStatusCode.InternalServerError, HttpStatusCode.BadGateway,
        HttpStatusCode.ServiceUnavailable, HttpStatusCode.GatewayTimeout
    ];

    private readonly HttpClient _httpClient;
    private readonly HttpClientHandler _handler;
    private readonly X509Certificate2? _customCa;
    private readonly ConcurrentDictionary<string, RedfishResource> _cache = new(StringComparer.Ordinal);
    private bool _disposed;

    public RedfishClient(string host, ConnectionSettings settings)
    {
        Host = host;
        Settings = settings.Clone();
        HostParser.ValidateSingleHost(host);
        var defaultPort = Settings.Scheme == "https" ? 443 : 80;
        var port = Settings.Port == defaultPort ? "" : $":{Settings.Port}";
        BaseUri = new Uri($"{Settings.Scheme}://{HostParser.HostForUrl(host)}{port}");
        if (Settings.CaFilePath is { Length: > 0 })
            _customCa = X509CertificateLoader.LoadCertificateFromFile(Settings.CaFilePath);
        _handler = new HttpClientHandler
        {
            AllowAutoRedirect = false,
            AutomaticDecompression = DecompressionMethods.None,
            ServerCertificateCustomValidationCallback = ValidateCertificate
        };
        _httpClient = new HttpClient(_handler, disposeHandler: true)
        {
            Timeout = Timeout.InfiniteTimeSpan
        };
        _httpClient.DefaultRequestHeaders.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        _httpClient.DefaultRequestHeaders.TryAddWithoutValidation("Accept-Encoding", "identity");
        _httpClient.DefaultRequestHeaders.UserAgent.ParseAdd("BMC-RedfishViewer-WinUI/1.2.0");
        var token = Convert.ToBase64String(Encoding.UTF8.GetBytes($"{Settings.UserName}:{Settings.Password}"));
        _httpClient.DefaultRequestHeaders.Authorization = new AuthenticationHeaderValue("Basic", token);
    }

    public string Host { get; }
    public Uri BaseUri { get; }
    public ConnectionSettings Settings { get; }

    public void ClearCache() => _cache.Clear();

    public Uri MakeUri(string path)
    {
        if (string.IsNullOrWhiteSpace(path))
            path = "/redfish/v1/";
        Uri uri;
        if (path.StartsWith("http://", StringComparison.OrdinalIgnoreCase) || path.StartsWith("https://", StringComparison.OrdinalIgnoreCase))
        {
            if (!Uri.TryCreate(path, UriKind.Absolute, out uri!))
                throw new RedfishError("Redfish URL 无效", path);
        }
        else if (path.StartsWith('/'))
        {
            uri = new Uri(BaseUri, path);
        }
        else
        {
            uri = new Uri(BaseUri, $"/redfish/v1/{path}");
        }
        EnsureSameOrigin(uri);
        return uri;
    }

    public async Task<RedfishResource> GetAsync(string path, bool refresh = false, CancellationToken cancellationToken = default, int? retries = null)
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
        var uri = MakeUri(path);
        if (!refresh && _cache.TryGetValue(uri.AbsoluteUri, out var cached))
            return cached;
        Exception? lastError = null;
        var retryCount = Math.Max(0, retries ?? Settings.Retries);
        for (var attempt = 0; attempt <= retryCount; attempt++)
        {
            try
            {
                using var timeoutSource = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
                timeoutSource.CancelAfter(TimeSpan.FromSeconds(Settings.TimeoutSeconds));
                var (response, finalUri) = await SendWithRedirectsAsync(uri, timeoutSource.Token);
                using (response)
                {
                    if (!response.IsSuccessStatusCode)
                    {
                        var body = await ReadErrorBodyAsync(response, timeoutSource.Token);
                        var message = RedfishJson.ErrorMessage(body);
                        if (string.IsNullOrEmpty(message))
                            message = response.ReasonPhrase ?? "请求失败";
                        var error = new RedfishError(message, finalUri.AbsoluteUri, response.StatusCode);
                        if (TransientStatuses.Contains(response.StatusCode) && attempt < retryCount)
                        {
                            await Task.Delay(RetryDelay(response.Headers, attempt), cancellationToken);
                            lastError = error;
                            continue;
                        }
                        throw error;
                    }
                    var resource = await ReadResponseAsync(response, finalUri, timeoutSource.Token);
                    if (TransientStatuses.Contains(resource.Status) && attempt < retryCount)
                        continue;
                    _cache[uri.AbsoluteUri] = resource;
                    return resource;
                }
            }
            catch (RedfishError)
            {
                throw;
            }
            catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
            {
                throw;
            }
            catch (Exception ex) when (ex is HttpRequestException or IOException or OperationCanceledException or TimeoutException)
            {
                lastError = ex;
                if (attempt >= retryCount)
                    break;
                await Task.Delay(TimeSpan.FromSeconds(Math.Min(2.0, 0.5 * (attempt + 1))), cancellationToken);
            }
        }
        var messageText = lastError is OperationCanceledException ? "请求超时" : lastError?.Message ?? "请求失败";
        throw new RedfishError(messageText, uri.AbsoluteUri, inner: lastError);
    }

    public async Task<JsonNode> GetJsonAsync(string path, bool refresh = false, CancellationToken cancellationToken = default, int? retries = null)
    {
        var resource = await GetAsync(path, refresh, cancellationToken, retries);
        return resource.Data ?? throw new RedfishError($"响应不是有效 JSON（{resource.ContentType}）", resource.Url, resource.Status);
    }

    public async Task ResetSystemAsync(string target, string resetType, CancellationToken cancellationToken = default)
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
        var allowedTypes = new[] { "On", "GracefulShutdown", "ForceOff", "ForceRestart", "PowerCycle" };
        if (!allowedTypes.Contains(resetType, StringComparer.Ordinal))
            throw new ArgumentException($"不支持的 ResetType: {resetType}", nameof(resetType));
        var uri = MakeUri(target);
        if (!uri.AbsolutePath.EndsWith("/Actions/ComputerSystem.Reset", StringComparison.OrdinalIgnoreCase))
            throw new RedfishError("Reset target 不符合预期路径", uri.AbsoluteUri);
        await SendResetAsync(uri, resetType, "电源操作", cancellationToken);
    }

    public async Task ResetManagerAsync(string target, CancellationToken cancellationToken = default)
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
        var uri = MakeUri(target);
        if (!uri.AbsolutePath.Equals("/redfish/v1/Managers/Self/Actions/Manager.Reset", StringComparison.OrdinalIgnoreCase))
            throw new RedfishError("Manager Reset target 必须使用 /redfish/v1/Managers/Self/Actions/Manager.Reset", uri.AbsoluteUri);
        await SendResetAsync(uri, "ForceRestart", "BMC 重启", cancellationToken);
    }

    private async Task SendResetAsync(Uri uri, string resetType, string operationName, CancellationToken cancellationToken)
    {
        using var timeoutSource = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        timeoutSource.CancelAfter(TimeSpan.FromSeconds(Settings.TimeoutSeconds));
        using var request = new HttpRequestMessage(HttpMethod.Post, uri)
        {
            Content = new StringContent(JsonSerializer.Serialize(new { ResetType = resetType }), Encoding.UTF8, "application/json")
        };
        using var response = await _httpClient.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, timeoutSource.Token);
        if (!response.IsSuccessStatusCode)
        {
            var body = await ReadErrorBodyAsync(response, timeoutSource.Token);
            var message = RedfishJson.ErrorMessage(body);
            if (string.IsNullOrEmpty(message))
                message = response.ReasonPhrase ?? $"{operationName}失败";
            throw new RedfishError(message, uri.AbsoluteUri, response.StatusCode);
        }
        var responseBody = await ReadErrorBodyAsync(response, timeoutSource.Token);
        if (string.IsNullOrWhiteSpace(responseBody))
            return;
        try
        {
            var data = JsonNode.Parse(responseBody);
            var state = RedfishJson.GetString(data, "TaskState") ?? "";
            var failed = state.Contains("cancel", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("exception", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("error", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("fail", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("kill", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("interrupt", StringComparison.OrdinalIgnoreCase) ||
                         state.Contains("abort", StringComparison.OrdinalIgnoreCase);
            if (!failed)
                return;
            var message = RedfishJson.GetString(data, "Message") ?? "";
            if (RedfishJson.GetProperty(data, "Messages") is JsonArray messages && messages.Count > 0)
            {
                message = RedfishJson.GetString(messages[0], "Message") ?? message;
                var resolution = RedfishJson.GetString(messages[0], "Resolution") ?? "";
                if (resolution.Length > 0)
                    message = $"{message} {resolution}";
            }
            if (string.IsNullOrWhiteSpace(message))
                message = $"{operationName}未执行（TaskState: {state}）";
            throw new RedfishError(message, uri.AbsoluteUri, response.StatusCode);
        }
        catch (JsonException)
        {
        }
    }

    public async Task ClearLogAsync(RedfishResource resource, CancellationToken cancellationToken = default)
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
        if (resource.Data is not JsonObject resourceObject || RedfishJson.GetProperty(resourceObject, "Actions") is not JsonObject actions)
            throw new RedfishError("当前资源没有 LogService.ClearLog Action", resource.Url);
        var action = actions.FirstOrDefault(pair => pair.Key.EndsWith("LogService.ClearLog", StringComparison.OrdinalIgnoreCase));
        var target = RedfishJson.GetString(action.Value, "target");
        if (string.IsNullOrWhiteSpace(target))
            throw new RedfishError("当前资源没有 LogService.ClearLog Action", resource.Url);
        var uri = MakeUri(target);
        if (!uri.AbsolutePath.EndsWith("/Actions/LogService.ClearLog", StringComparison.OrdinalIgnoreCase))
            throw new RedfishError("ClearLog target 不符合预期路径", uri.AbsoluteUri);

        using var timeoutSource = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        timeoutSource.CancelAfter(TimeSpan.FromSeconds(Settings.TimeoutSeconds));
        using var request = new HttpRequestMessage(HttpMethod.Post, uri)
        {
            Content = new StringContent("{}", Encoding.UTF8, "application/json")
        };
        using var response = await _httpClient.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, timeoutSource.Token);
        if (!response.IsSuccessStatusCode)
        {
            var body = await ReadErrorBodyAsync(response, timeoutSource.Token);
            var message = RedfishJson.ErrorMessage(body);
            if (string.IsNullOrEmpty(message))
                message = response.ReasonPhrase ?? "清除日志失败";
            throw new RedfishError(message, uri.AbsoluteUri, response.StatusCode);
        }
    }

    public async Task<IReadOnlyList<RedfishMember>> GetCollectionAsync(
        string path,
        bool expand = true,
        int limit = 0,
        IProgress<CollectionProgress>? progress = null,
        CancellationToken cancellationToken = default,
        int? retries = null)
    {
        var items = new List<RedfishMember>();
        var seenPages = new HashSet<string>(StringComparer.Ordinal);
        var pagePath = path;
        while (!string.IsNullOrEmpty(pagePath))
        {
            if (!seenPages.Add(pagePath))
                break;
            cancellationToken.ThrowIfCancellationRequested();
            var resource = await GetAsync(pagePath, cancellationToken: cancellationToken, retries: retries);
            if (resource.Data is not JsonObject collection)
                throw new RedfishError("集合响应不是 JSON 对象", resource.Url, resource.Status);
            var members = RedfishJson.GetProperty(collection, "Members") as JsonArray ?? [];
            foreach (var member in members)
            {
                if (member is not JsonObject memberObject)
                    continue;
                var url = RedfishJson.GetString(memberObject, "@odata.id") ?? "";
                JsonNode? expanded = memberObject;
                if (expand && url.Length > 0)
                {
                    var meaningfulKeys = new[] { "Name", "Created", "Message", "Status", "Model", "ProcessorType", "Reading" };
                    if (memberObject.Count <= 3 || !meaningfulKeys.Any(key => memberObject.ContainsKey(key)))
                        expanded = await GetJsonAsync(url, cancellationToken: cancellationToken, retries: retries);
                }
                items.Add(new RedfishMember(url, expanded));
                progress?.Report(new CollectionProgress(items.Count, members.Count, url));
                if (limit > 0 && items.Count >= limit)
                    return items;
            }
            pagePath = RedfishJson.GetString(collection, "Members@odata.nextLink") ?? "";
        }
        return items;
    }

    public void Dispose()
    {
        if (_disposed)
            return;
        _disposed = true;
        _httpClient.Dispose();
        _customCa?.Dispose();
    }

    private async Task<(HttpResponseMessage Response, Uri FinalUri)> SendWithRedirectsAsync(Uri uri, CancellationToken cancellationToken)
    {
        var current = uri;
        for (var redirect = 0; redirect <= 5; redirect++)
        {
            using var request = new HttpRequestMessage(HttpMethod.Get, current);
            var response = await _httpClient.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellationToken);
            var status = (int)response.StatusCode;
            if (status is not (301 or 302 or 303 or 307 or 308))
                return (response, current);
            var location = response.Headers.Location;
            if (location is null)
                return (response, current);
            var target = location.IsAbsoluteUri ? location : new Uri(current, location);
            if (!IsSameOrigin(target))
            {
                response.Dispose();
                throw new RedfishError("拒绝跳转到其他主机", target.AbsoluteUri);
            }
            response.Dispose();
            current = target;
        }
        throw new RedfishError("重定向次数过多", uri.AbsoluteUri);
    }

    private async Task<RedfishResource> ReadResponseAsync(HttpResponseMessage response, Uri finalUri, CancellationToken cancellationToken)
    {
        var headers = response.Headers.Concat(response.Content.Headers)
            .GroupBy(pair => pair.Key, StringComparer.OrdinalIgnoreCase)
            .ToDictionary(group => group.Key, group => string.Join(", ", group.SelectMany(pair => pair.Value)), StringComparer.OrdinalIgnoreCase);
        var contentType = response.Content.Headers.ContentType?.ToString() ?? "";
        if (response.StatusCode == HttpStatusCode.NoContent || contentType.StartsWith("text/event-stream", StringComparison.OrdinalIgnoreCase))
            return new RedfishResource { Url = finalUri.AbsoluteUri, Status = response.StatusCode, Headers = headers, ContentType = contentType };
        var readable = contentType.Length == 0 || contentType.Contains("json", StringComparison.OrdinalIgnoreCase) ||
                       contentType.Contains("xml", StringComparison.OrdinalIgnoreCase) || contentType.StartsWith("text/", StringComparison.OrdinalIgnoreCase);
        if (!readable)
            return new RedfishResource { Url = finalUri.AbsoluteUri, Status = response.StatusCode, Headers = headers, ContentType = contentType };
        if (response.Content.Headers.ContentLength > MaxBodyBytes)
            throw new RedfishError($"响应超过 {MaxBodyBytes} 字节，未读取正文", finalUri.AbsoluteUri, response.StatusCode);
        await using var stream = await response.Content.ReadAsStreamAsync(cancellationToken);
        var body = await ReadLimitedAsync(stream, MaxBodyBytes, false, cancellationToken);
        var encoding = Encoding.UTF8;
        var charset = response.Content.Headers.ContentType?.CharSet?.Trim('"');
        if (!string.IsNullOrEmpty(charset))
        {
            try { encoding = Encoding.GetEncoding(charset); }
            catch (ArgumentException) { }
        }
        var text = encoding.GetString(body);
        JsonNode? data = null;
        if (!string.IsNullOrWhiteSpace(text))
        {
            try { data = JsonNode.Parse(text); }
            catch (JsonException) { }
        }
        return new RedfishResource
        {
            Url = finalUri.AbsoluteUri, Status = response.StatusCode, Headers = headers,
            ContentType = contentType, Text = text, Data = data
        };
    }

    private static async Task<string> ReadErrorBodyAsync(HttpResponseMessage response, CancellationToken cancellationToken)
    {
        try
        {
            await using var stream = await response.Content.ReadAsStreamAsync(cancellationToken);
            var body = await ReadLimitedAsync(stream, 1024 * 1024, true, cancellationToken);
            return Encoding.UTF8.GetString(body);
        }
        catch (Exception ex) when (ex is not OperationCanceledException)
        {
            return "";
        }
    }

    private static async Task<byte[]> ReadLimitedAsync(Stream stream, int maximum, bool truncate, CancellationToken cancellationToken)
    {
        using var memory = new MemoryStream();
        var buffer = new byte[81920];
        while (true)
        {
            var read = await stream.ReadAsync(buffer, cancellationToken);
            if (read == 0)
                break;
            if (memory.Length + read > maximum)
            {
                if (!truncate)
                    throw new IOException($"响应超过 {maximum} 字节");
                var remaining = (int)(maximum - memory.Length);
                await memory.WriteAsync(buffer.AsMemory(0, remaining), cancellationToken);
                break;
            }
            await memory.WriteAsync(buffer.AsMemory(0, read), cancellationToken);
        }
        return memory.ToArray();
    }

    private bool ValidateCertificate(HttpRequestMessage request, X509Certificate2? certificate, X509Chain? chain, SslPolicyErrors errors)
    {
        if (Settings.Insecure)
            return true;
        if (certificate is null || errors.HasFlag(SslPolicyErrors.RemoteCertificateNameMismatch))
            return false;
        if (_customCa is null)
            return errors == SslPolicyErrors.None;
        using var customChain = new X509Chain();
        customChain.ChainPolicy.TrustMode = X509ChainTrustMode.CustomRootTrust;
        customChain.ChainPolicy.CustomTrustStore.Add(_customCa);
        customChain.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;
        using var copy = new X509Certificate2(certificate);
        return customChain.Build(copy);
    }

    private bool IsSameOrigin(Uri uri) =>
        (uri.Scheme == Uri.UriSchemeHttp || uri.Scheme == Uri.UriSchemeHttps) &&
        string.Equals(uri.Scheme, BaseUri.Scheme, StringComparison.OrdinalIgnoreCase) &&
        string.Equals(uri.Host, BaseUri.Host, StringComparison.OrdinalIgnoreCase) && uri.Port == BaseUri.Port &&
        string.IsNullOrEmpty(uri.UserInfo);

    private void EnsureSameOrigin(Uri uri)
    {
        if (!IsSameOrigin(uri))
            throw new RedfishError("拒绝访问非本 BMC 地址", uri.AbsoluteUri);
    }

    private static TimeSpan RetryDelay(HttpResponseHeaders headers, int attempt)
    {
        if (headers.RetryAfter?.Delta is { } delta)
            return TimeSpan.FromSeconds(Math.Clamp(delta.TotalSeconds, 0, 5));
        return TimeSpan.FromSeconds(Math.Min(2.0, 0.5 * (attempt + 1)));
    }
}
