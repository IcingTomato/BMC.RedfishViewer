using System.Text.Json.Nodes;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public sealed class RedfishService
{
    public const string HgxLogServiceUrl = "/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog";
    public const string HgxLogEntriesUrl = "/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog/Entries";

    private readonly RedfishClient _client;
    private IReadOnlyList<OwnerResource>? _owners;
    private IReadOnlyList<LogService>? _logServices;

    public RedfishService(RedfishClient client)
    {
        _client = client;
    }

    public RedfishClient Client => _client;
    public List<string> DiscoveryErrors { get; } = [];

    public void Reset()
    {
        _client.ClearCache();
        _owners = null;
        _logServices = null;
        DiscoveryErrors.Clear();
    }

    public Task<JsonNode> RootAsync(bool refresh = false, CancellationToken cancellationToken = default) =>
        _client.GetJsonAsync("/redfish/v1/", refresh, cancellationToken);

    public async Task<IReadOnlyList<OwnerResource>> OwnersAsync(bool refresh = false, CancellationToken cancellationToken = default)
    {
        if (_owners is not null && !refresh)
            return _owners;
        if (refresh)
            DiscoveryErrors.Clear();
        var root = await RootAsync(refresh, cancellationToken);
        var owners = new List<OwnerResource>();
        foreach (var kind in new[] { "Systems", "Chassis", "Managers" })
        {
            var link = RedfishJson.Link(root, kind);
            if (link.Length == 0)
                continue;
            try
            {
                var members = await _client.GetCollectionAsync(link, cancellationToken: cancellationToken);
                owners.AddRange(members.Select(member => new OwnerResource(kind, member.Url, member.Data)));
            }
            catch (RedfishError error)
            {
                DiscoveryErrors.Add($"{kind}: {error}");
            }
        }
        _owners = owners;
        return owners;
    }

    public async Task<IReadOnlyList<LogService>> LogServicesAsync(bool refresh = false, CancellationToken cancellationToken = default)
    {
        if (_logServices is not null && !refresh)
            return _logServices;
        var services = new List<LogService>();
        foreach (var owner in await OwnersAsync(refresh, cancellationToken))
        {
            var link = RedfishJson.Link(owner.Data, "LogServices");
            if (link.Length == 0)
                continue;
            try
            {
                var members = await _client.GetCollectionAsync(link, cancellationToken: cancellationToken);
                services.AddRange(members.Select(member => new LogService
                {
                    Owner = $"{owner.Kind}/{owner.Name}", Url = member.Url, Data = member.Data
                }));
            }
            catch (RedfishError error)
            {
                DiscoveryErrors.Add($"{owner.Name}/LogServices: {error}");
            }
        }
        _logServices = services;
        return services;
    }

    public async Task<LogQueryResult> CollectLogsAsync(
        string mode,
        LogFilter filter,
        int limit = 0,
        string? specificServiceUrl = null,
        IProgress<LogProgress>? progress = null,
        CancellationToken cancellationToken = default)
    {
        IReadOnlyList<LogService> services;
        if (mode == "hgx")
        {
            services =
            [
                new LogService
                {
                    Owner = "Systems/HGX_Baseboard_0",
                    Url = HgxLogServiceUrl,
                    Data = new JsonObject
                    {
                        ["Id"] = "EventLog",
                        ["Name"] = "HGX EventLog",
                        ["Entries"] = new JsonObject { ["@odata.id"] = HgxLogEntriesUrl }
                    }
                }
            ];
        }
        else
        {
            var available = await LogServicesAsync(cancellationToken: cancellationToken);
            if (!string.IsNullOrEmpty(specificServiceUrl))
            {
                services = available.Where(service => service.Url == specificServiceUrl).ToArray();
                if (services.Count == 0)
                    throw new RedfishError("The specified log service was not found", specificServiceUrl);
            }
            else
            {
                services = SelectLogServices(available, mode);
            }
        }
        var records = new List<LogRecord>();
        var errors = new List<string>();
        foreach (var service in services)
        {
            cancellationToken.ThrowIfCancellationRequested();
            if (limit > 0 && records.Count >= limit)
                break;
            var link = RedfishJson.Link(service.Data, "Entries");
            if (link.Length == 0)
                continue;
            var remaining = limit > 0 ? limit - records.Count : 0;
            var fetchLimit = remaining > 0 && !filter.IsActive ? remaining : 0;
            try
            {
                var members = await _client.GetCollectionAsync(link, limit: fetchLimit, cancellationToken: cancellationToken, retries: mode == "hgx" ? 0 : null);
                foreach (var member in members)
                {
                    var timestamp = RedfishJson.EntryTimestamp(member.Data);
                    if (!filter.Matches(timestamp))
                        continue;
                    records.Add(new LogRecord { Service = service, Url = member.Url, Data = member.Data });
                    if (limit > 0 && records.Count >= limit)
                        break;
                }
                progress?.Report(new LogProgress(service.Name, records.Count));
            }
            catch (RedfishError error)
            {
                errors.Add($"{service.Name}: {error}");
            }
        }
        var sorted = records.OrderByDescending(record => RedfishJson.TimestampSortKey(record.Timestamp)).ToArray();
        return new LogQueryResult(sorted, errors);
    }

    public async Task<ComponentResult> GetComponentAsync(string key, int limit = 0, CancellationToken cancellationToken = default)
    {
        if (!RedfishJson.ComponentLabels.ContainsKey(key))
            throw new RedfishError($"Unknown component: {key}");
        var results = new List<ComponentItem>();
        var errors = new List<string>();
        var seen = new HashSet<string>(StringComparer.Ordinal);

        void Add(string url, JsonNode? data)
        {
            if (data is null || (url.Length > 0 && seen.Contains(url)) || (limit > 0 && results.Count >= limit))
                return;
            if (url.Length > 0)
                seen.Add(url);
            results.Add(new ComponentItem(url, data));
        }

        async Task AddCollectionAsync(string link, Func<JsonNode?, string, bool>? predicate = null)
        {
            if (link.Length == 0 || (limit > 0 && results.Count >= limit))
                return;
            try
            {
                var members = await _client.GetCollectionAsync(link, cancellationToken: cancellationToken);
                foreach (var member in members)
                {
                    if (predicate is null || predicate(member.Data, member.Url))
                        Add(member.Url, member.Data);
                    if (limit > 0 && results.Count >= limit)
                        break;
                }
            }
            catch (RedfishError error)
            {
                errors.Add(error.ToString());
            }
        }

        if (key is "system" or "chassis" or "bmc")
        {
            var kind = key == "system" ? "Systems" : key == "chassis" ? "Chassis" : "Managers";
            foreach (var owner in await OwnersAsync(cancellationToken: cancellationToken))
            {
                if (owner.Kind == kind)
                    Add(owner.Url, owner.Data);
            }
            return new ComponentResult(key, results, errors);
        }

        var root = await RootAsync(cancellationToken: cancellationToken);
        if (key == "firmware")
        {
            var updateUrl = RedfishJson.Link(root, "UpdateService");
            if (updateUrl.Length > 0)
            {
                try
                {
                    var update = await _client.GetJsonAsync(updateUrl, cancellationToken: cancellationToken);
                    await AddCollectionAsync(RedfishJson.Link(update, "FirmwareInventory"));
                }
                catch (RedfishError error)
                {
                    errors.Add(error.ToString());
                }
            }
            return new ComponentResult(key, results, errors);
        }

        if (key is "account" or "certificate" or "event" or "task")
        {
            var rootKey = key == "account" ? "AccountService" : key == "certificate" ? "CertificateService" : key == "event" ? "EventService" : "TaskService";
            var childKey = key == "account" ? "Accounts" : key == "task" ? "Tasks" : "";
            var url = RedfishJson.Link(root, rootKey);
            if (url.Length > 0)
            {
                try
                {
                    var data = await _client.GetJsonAsync(url, cancellationToken: cancellationToken);
                    Add(url, data);
                    if (childKey.Length > 0)
                        await AddCollectionAsync(RedfishJson.Link(data, childKey));
                }
                catch (RedfishError error)
                {
                    errors.Add(error.ToString());
                }
            }
            return new ComponentResult(key, results, errors);
        }

        foreach (var owner in await OwnersAsync(cancellationToken: cancellationToken))
        {
            cancellationToken.ThrowIfCancellationRequested();
            if (limit > 0 && results.Count >= limit)
                break;
            var properties = new List<(string Name, Func<JsonNode?, string, bool>? Predicate)>();
            if (key is "cpu" or "gpu" && owner.Kind == "Systems")
                properties.Add(("Processors", (data, url) => MatchesProcessor(key, data, url)));
            else if (key == "memory" && owner.Kind == "Systems")
                properties.Add(("Memory", null));
            else if (key == "storage" && owner.Kind == "Systems")
                properties.AddRange([("Storage", null), ("SimpleStorage", null)]);
            else if (key == "network" && owner.Kind is "Systems" or "Managers")
                properties.Add(("EthernetInterfaces", null));
            else if (key == "network" && owner.Kind == "Chassis")
                properties.Add(("NetworkAdapters", null));
            else if (key == "pcie" && owner.Kind is "Systems" or "Chassis")
                properties.Add(("PCIeDevices", null));
            else if (key == "bios" && owner.Kind == "Systems")
                properties.Add(("Bios", null));
            else if (key == "fan" && owner.Kind == "Chassis")
                properties.AddRange([("ThermalSubsystem", null), ("Thermal", null)]);
            else if (key == "power" && owner.Kind == "Chassis")
                properties.AddRange([("PowerSubsystem", null), ("Power", null)]);
            else if (key == "sensor" && owner.Kind == "Chassis")
                properties.Add(("Sensors", null));

            foreach (var property in properties)
            {
                var link = RedfishJson.Link(owner.Data, property.Name);
                if (link.Length == 0)
                    continue;
                if (key is "fan" or "power")
                {
                    try
                    {
                        var data = await _client.GetJsonAsync(link, cancellationToken: cancellationToken);
                        if (key == "power")
                            Add(link, data);
                        var childKeys = key == "fan" ? new[] { "Fans" } : new[] { "PowerSupplies", "Voltages", "PowerControl" };
                        foreach (var childKey in childKeys)
                        {
                            var child = RedfishJson.GetProperty(data, childKey);
                            if (child is JsonObject childObject)
                            {
                                var childLink = RedfishJson.GetString(childObject, "@odata.id") ?? "";
                                if (childLink.Length > 0)
                                    await AddCollectionAsync(childLink);
                                else if (childObject.Count > 1)
                                    Add("", childObject);
                            }
                            else if (child is JsonArray childArray)
                            {
                                foreach (var member in childArray.OfType<JsonObject>())
                                {
                                    JsonNode? memberData = member;
                                    var memberUrl = RedfishJson.GetString(member, "@odata.id") ?? "";
                                    if (memberUrl.Length > 0 && member.Count <= 3)
                                    {
                                        try { memberData = await _client.GetJsonAsync(memberUrl, cancellationToken: cancellationToken); }
                                        catch (RedfishError error) { errors.Add(error.ToString()); continue; }
                                    }
                                    Add(memberUrl, memberData);
                                }
                            }
                        }
                    }
                    catch (RedfishError error)
                    {
                        errors.Add(error.ToString());
                    }
                }
                else if (key == "bios")
                {
                    try { Add(link, await _client.GetJsonAsync(link, cancellationToken: cancellationToken)); }
                    catch (RedfishError error) { errors.Add(error.ToString()); }
                }
                else
                {
                    await AddCollectionAsync(link, property.Predicate);
                }
            }
        }
        if (key == "memory")
            await LoadGpuMemoryMetricsAsync(results, errors, cancellationToken);
        return new ComponentResult(key, results, errors);
    }

    private async Task LoadGpuMemoryMetricsAsync(List<ComponentItem> items, List<string> errors, CancellationToken cancellationToken)
    {
        foreach (var item in items.Where(item => item.IsGpuDram && item.Url.Length > 0))
        {
            var link = RedfishJson.Link(item.Data, "MemoryMetrics");
            if (link.Length == 0)
                link = $"{item.Url.TrimEnd('/')}/MemoryMetrics";
            try
            {
                item.Metrics = await _client.GetJsonAsync(link, cancellationToken: cancellationToken);
            }
            catch (RedfishError error)
            {
                errors.Add($"{item.Name} MemoryMetrics: {error}");
            }
        }
    }

    private static IReadOnlyList<LogService> SelectLogServices(IReadOnlyList<LogService> services, string mode)
    {
        if (mode == "all")
            return services;
        var selected = mode == "sel"
            ? services.Where(service =>
                string.Equals(RedfishJson.GetString(service.Data, "Id"), "sel", StringComparison.OrdinalIgnoreCase) ||
                new[] { "sel", "ipmi sel", "sel log" }.Contains(RedfishJson.GetString(service.Data, "Name")?.ToLowerInvariant()) ||
                service.Url.TrimEnd('/').EndsWith("/logservices/sel", StringComparison.OrdinalIgnoreCase)).ToArray()
            : services.Where(service => $"{service.Owner} {service.Url}".Contains("hgx", StringComparison.OrdinalIgnoreCase)).ToArray();
        if (selected.Length == 0)
        {
            var availableNames = string.Join(", ", services.Select(service => service.Name));
            throw new RedfishError($"No {mode.ToUpperInvariant()} log service was found. Available services: {(availableNames.Length > 0 ? availableNames : "none")}");
        }
        return selected;
    }

    private static bool MatchesProcessor(string key, JsonNode? data, string url)
    {
        var text = $"{RedfishJson.GetString(data, "ProcessorType")} {RedfishJson.GetString(data, "Id")} {RedfishJson.GetString(data, "Name")} {url}";
        return text.Contains(key, StringComparison.OrdinalIgnoreCase);
    }
}
