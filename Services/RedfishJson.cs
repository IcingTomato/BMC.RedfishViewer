using System.Globalization;
using System.Net;
using System.Text;
using System.Text.Json;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public static partial class RedfishJson
{
    private static readonly JsonSerializerOptions IndentedJson = new() { WriteIndented = true };

    private static readonly Dictionary<string, string> KeyLabels = new()
    {
        ["Id"] = "ID", ["Name"] = "Name", ["Description"] = "Description", ["Status"] = "Status",
        ["Health"] = "Health", ["HealthRollup"] = "Health Rollup", ["State"] = "Status", ["PowerState"] = "Power State",
        ["Manufacturer"] = "Manufacturer", ["Model"] = "Model", ["SerialNumber"] = "Serial Number", ["PartNumber"] = "Part Number",
        ["SKU"] = "SKU", ["AssetTag"] = "Asset Tag", ["UUID"] = "UUID", ["Product"] = "Product", ["Vendor"] = "Vendor", ["FirmwareVersion"] = "Firmware Version",
        ["Version"] = "Version", ["RedfishVersion"] = "Redfish Version", ["ProcessorType"] = "Processor Type",
        ["Socket"] = "Socket", ["TotalCores"] = "Total Cores", ["TotalThreads"] = "Total Threads", ["MaxSpeedMHz"] = "Max Speed",
        ["MemorySizeMiB"] = "Memory Size", ["CapacityMiB"] = "Capacity", ["SpeedMHz"] = "Speed", ["Created"] = "Created",
        ["EventTimestamp"] = "Event Time", ["Severity"] = "Severity", ["Message"] = "Message", ["MessageId"] = "Message ID",
        ["EntryType"] = "Entry Type", ["OriginOfCondition"] = "Event Source", ["Resolution"] = "Recommended Action",
        ["Reading"] = "Reading", ["ReadingUnits"] = "Units", ["BandwidthPercent"] = "Bandwidth Utilization",
        ["CapacityUtilizationPercent"] = "Capacity Utilization", ["OperatingSpeedMHz"] = "Operating Speed", ["LifeTime"] = "Lifetime",
        ["UpperThresholdCritical"] = "Upper Critical",
        ["UpperThresholdFatal"] = "Upper Fatal", ["LowerThresholdCritical"] = "Lower Critical", ["LowerThresholdFatal"] = "Lower Fatal",
        ["LinkStatus"] = "Link Status", ["MACAddress"] = "MAC Address", ["IPv4Addresses"] = "IPv4 Addresses",
        ["IPv6Addresses"] = "IPv6 Addresses", ["Address"] = "Address", ["SubnetMask"] = "Subnet Mask",
        ["Gateway"] = "Gateway", ["Enabled"] = "Enabled", ["UserName"] = "Username", ["RoleId"] = "Role",
        ["Locked"] = "Locked", ["Members"] = "Members", ["Actions"] = "Actions"
    };

    private static readonly Dictionary<string, string> StatusWords = new()
    {
        ["OK"] = "OK", ["Good"] = "OK", ["Enabled"] = "Enabled", ["Disabled"] = "Disabled",
        ["Absent"] = "Absent", ["StandbyOffline"] = "Standby Offline", ["StandbySpare"] = "Standby Spare",
        ["InTest"] = "In Test", ["Starting"] = "Starting", ["Updating"] = "Updating",
        ["UnavailableOffline"] = "Unavailable Offline", ["Deferring"] = "Deferred", ["Quiesced"] = "Quiesced",
        ["Warning"] = "Warning", ["Critical"] = "Critical", ["Fatal"] = "Fatal", ["Informational"] = "Info",
        ["On"] = "On", ["Off"] = "Off"
    };

    public static readonly IReadOnlyDictionary<string, string> RootLabels = new Dictionary<string, string>
    {
        ["Systems"] = "Computer System", ["Chassis"] = "Chassis & Components", ["Managers"] = "Management Controller",
        ["AccountService"] = "Accounts & Access", ["SessionService"] = "Session Service", ["EventService"] = "Event Service",
        ["TaskService"] = "Task Service", ["UpdateService"] = "Firmware & Updates", ["CertificateService"] = "Certificate Service",
        ["Registries"] = "Message Registries", ["JsonSchemas"] = "JSON Schema", ["TelemetryService"] = "Telemetry Service",
        ["CompositionService"] = "Composition Service", ["Cables"] = "Cables", ["Fabrics"] = "Fabrics",
        ["Facilities"] = "Facilities", ["ResourceBlocks"] = "Resource Blocks", ["Storage"] = "Storage Service", ["LicenseService"] = "License Service"
    };

    public static readonly IReadOnlyDictionary<string, string> ComponentLabels = new Dictionary<string, string>
    {
        ["system"] = "Computer System", ["chassis"] = "Chassis", ["bmc"] = "BMC Management Controller",
        ["cpu"] = "CPU Processors", ["gpu"] = "GPU Processors", ["memory"] = "Memory / GPU Memory", ["storage"] = "Storage",
        ["network"] = "Network Interfaces", ["pcie"] = "PCIe Devices", ["bios"] = "BIOS", ["fan"] = "Fans",
        ["power"] = "Power", ["sensor"] = "Sensors", ["firmware"] = "Firmware Inventory", ["account"] = "Accounts",
        ["certificate"] = "Certificates", ["event"] = "Event Service", ["task"] = "Tasks"
    };

    private static readonly string[] SummaryPriority =
    [
        "Id", "Name", "Model", "Manufacturer", "SerialNumber", "PartNumber", "PowerState", "ProcessorType",
        "Socket", "TotalCores", "TotalThreads", "MaxSpeedMHz", "MemorySizeMiB", "CapacityMiB", "SpeedMHz",
        "FirmwareVersion", "Version", "RedfishVersion", "UUID", "Product", "Vendor", "Reading", "ReadingUnits",
        "BandwidthPercent", "CapacityUtilizationPercent", "OperatingSpeedMHz", "LinkStatus", "MACAddress", "UserName",
        "RoleId", "Created", "Severity", "Message", "MessageId"
    ];

    public static JsonNode? GetProperty(JsonNode? data, string name) =>
        data is JsonObject obj && obj.TryGetPropertyValue(name, out var value) ? value : null;

    public static string? GetString(JsonNode? data, string name)
    {
        var value = GetProperty(data, name);
        return value is JsonValue jsonValue && jsonValue.TryGetValue<string>(out var text) ? text : null;
    }

    public static string Link(JsonNode? data, string name) => GetString(GetProperty(data, name), "@odata.id") ?? "";

    public static string Translated(string key) => KeyLabels.GetValueOrDefault(key, key);

    public static string DisplayPath(string path)
    {
        var parts = Regex.Split(path, @"(\.|\[\d+\])");
        return string.Concat(parts.Select(part => string.IsNullOrEmpty(part) ? part : Translated(part)));
    }

    public static string ScalarText(JsonNode? node, string key = "")
    {
        if (node is null || node.GetValueKind() == JsonValueKind.Null)
            return "N/A";
        if (node is not JsonValue value)
            return node.ToJsonString();
        if (node.GetValueKind() == JsonValueKind.True)
            return "Yes";
        if (node.GetValueKind() == JsonValueKind.False)
            return "No";
        if (value.TryGetValue<string>(out var text))
        {
            text = Regex.Replace(text, @"\s+", " ").Trim();
            return StatusWords.GetValueOrDefault(text, text);
        }
        if (value.TryGetValue<long>(out var integer))
        {
            if (key.EndsWith("MiB", StringComparison.Ordinal))
                return $"{integer} MiB ({integer / 1024.0:F1} GiB)";
            if (key.EndsWith("Percent", StringComparison.Ordinal))
                return $"{integer}%";
            return key.EndsWith("MHz", StringComparison.Ordinal) ? $"{integer} MHz" : integer.ToString(CultureInfo.InvariantCulture);
        }
        if (value.TryGetValue<double>(out var number))
        {
            var plain = number.ToString("0.################", CultureInfo.InvariantCulture);
            if (key.EndsWith("MiB", StringComparison.Ordinal))
                return $"{plain} MiB ({number / 1024.0:F1} GiB)";
            if (key.EndsWith("Percent", StringComparison.Ordinal))
                return $"{plain}%";
            return key.EndsWith("MHz", StringComparison.Ordinal) ? $"{plain} MHz" : plain;
        }
        return value.ToString();
    }

    public static IReadOnlyList<PropertyRow> Flatten(JsonNode? data, string prefix = "", ISet<string>? skip = null)
    {
        var rows = new List<PropertyRow>();
        FlattenInto(data, prefix, skip ?? new HashSet<string>(), rows);
        return rows;
    }

    private static void FlattenInto(JsonNode? data, string prefix, ISet<string> skip, List<PropertyRow> rows)
    {
        if (data is JsonObject obj)
        {
            foreach (var pair in obj)
            {
                if (skip.Contains(pair.Key))
                    continue;
                var path = string.IsNullOrEmpty(prefix) ? pair.Key : $"{prefix}.{pair.Key}";
                if (pair.Value is JsonObject or JsonArray)
                    FlattenInto(pair.Value, path, skip, rows);
                else
                    rows.Add(new PropertyRow(DisplayPath(path), ScalarText(pair.Value, pair.Key)));
            }
        }
        else if (data is JsonArray array)
        {
            if (array.Count == 0)
            {
                rows.Add(new PropertyRow(DisplayPath(prefix), "Empty list"));
            }
            else if (array.All(item => item is not JsonObject and not JsonArray))
            {
                rows.Add(new PropertyRow(DisplayPath(prefix), string.Join(", ", array.Select(item => ScalarText(item, prefix)))));
            }
            else
            {
                for (var index = 0; index < array.Count; index++)
                {
                    var path = $"{prefix}[{index}]";
                    if (array[index] is JsonObject or JsonArray)
                        FlattenInto(array[index], path, skip, rows);
                    else
                        rows.Add(new PropertyRow(DisplayPath(path), ScalarText(array[index], prefix)));
                }
            }
        }
        else
        {
            rows.Add(new PropertyRow(DisplayPath(prefix), ScalarText(data, prefix)));
        }
    }

    public static string ResourceName(JsonNode? data, string url = "")
    {
        if (data is JsonObject)
        {
            foreach (var key in new[] { "Name", "Id", "IdVendor", "ProductName" })
            {
                var value = GetString(data, key);
                if (!string.IsNullOrEmpty(value))
                    return value;
            }
        }
        if (Uri.TryCreate(url, UriKind.Absolute, out var absolute))
            return Uri.UnescapeDataString(absolute.AbsolutePath.TrimEnd('/').Split('/').LastOrDefault() ?? "Redfish Resource");
        var path = url.TrimEnd('/');
        return string.IsNullOrEmpty(path) ? "Redfish Resource" : Uri.UnescapeDataString(path.Split('/').Last());
    }

    public static IReadOnlyList<PropertyRow> SummaryPairs(JsonNode? data)
    {
        if (data is not JsonObject obj)
            return [new PropertyRow("Value", ScalarText(data))];
        var pairs = new List<PropertyRow>();
        foreach (var key in SummaryPriority)
        {
            if (!obj.TryGetPropertyValue(key, out var value) || value is JsonObject or JsonArray)
                continue;
            pairs.Add(new PropertyRow(Translated(key), ScalarText(value, key)));
        }
        var status = GetProperty(obj, "Status");
        if (status is JsonObject)
        {
            var values = new List<string>();
            foreach (var key in new[] { "HealthRollup", "Health", "State" })
            {
                var value = GetProperty(status, key);
                if (value is not null)
                    values.Add($"{Translated(key)} {ScalarText(value, key)}");
            }
            if (values.Count > 0)
                pairs.Add(new PropertyRow("Status", string.Join("; ", values)));
        }
        else if (status is not null)
        {
            pairs.Add(new PropertyRow("Status", ScalarText(status, "Status")));
        }
        if (pairs.Count == 0)
            pairs.AddRange(Flatten(obj).Take(8));
        return pairs;
    }

    public static string SummaryText(JsonNode? data) =>
        string.Join("; ", SummaryPairs(data).Take(5).Select(pair => $"{pair.Name}={pair.Value}"));

    public static string EntryTimestamp(JsonNode? entry)
    {
        if (entry is not JsonObject)
            return "";
        foreach (var key in new[] { "Created", "EventTimestamp", "Timestamp", "@odata.timestamp" })
        {
            var value = GetString(entry, key);
            if (!string.IsNullOrEmpty(value))
                return value;
        }
        if (GetProperty(entry, "Oem") is JsonObject oem)
        {
            foreach (var vendor in oem)
            {
                foreach (var key in new[] { "Created", "EventTimestamp", "Timestamp" })
                {
                    var value = GetString(vendor.Value, key);
                    if (!string.IsNullOrEmpty(value))
                        return value;
                }
            }
        }
        return "";
    }

    public static DateTimeOffset? ParseLogDateTime(string? value)
    {
        if (string.IsNullOrWhiteSpace(value))
            return null;
        var text = value.Trim();
        if (Regex.IsMatch(text, @"^\d+(?:\.\d+)?$") && double.TryParse(text, NumberStyles.Float, CultureInfo.InvariantCulture, out var number))
        {
            try
            {
                return number > 100000000000
                    ? DateTimeOffset.FromUnixTimeMilliseconds((long)number).ToLocalTime()
                    : DateTimeOffset.FromUnixTimeSeconds((long)number).ToLocalTime();
            }
            catch (ArgumentOutOfRangeException)
            {
                return null;
            }
        }
        text = text.Replace("z", "+00:00").Replace("Z", "+00:00");
        if (DateTimeOffset.TryParse(text, CultureInfo.InvariantCulture,
                DateTimeStyles.AllowWhiteSpaces | DateTimeStyles.AssumeLocal, out var moment))
            return moment;
        return null;
    }

    public static long TimestampSortKey(string? value) =>
        ParseLogDateTime(value)?.ToUnixTimeMilliseconds() ?? 0;

    public static string OriginText(JsonNode? origin)
    {
        if (origin is JsonObject)
            return GetString(origin, "@odata.id") ?? GetString(origin, "Uri") ?? GetString(origin, "Name") ?? "";
        return origin is null ? "" : ScalarText(origin);
    }

    public static string RawJson(JsonNode? data) => data?.ToJsonString(IndentedJson) ?? "null";

    public static JsonNode? Clone(JsonNode? data) => data?.DeepClone();

    public static string ErrorMessage(string body)
    {
        try
        {
            var data = JsonNode.Parse(body);
            var error = GetProperty(data, "error");
            var message = GetString(error, "message");
            if (!string.IsNullOrEmpty(message))
                return message;
            if (GetProperty(error, "@Message.ExtendedInfo") is JsonArray extended && extended.Count > 0)
            {
                message = GetString(extended[0], "Message");
                if (!string.IsNullOrEmpty(message))
                    return message;
            }
            return GetString(data, "Message") ?? "";
        }
        catch (JsonException)
        {
            if (body.Trim() is not { Length: > 0 } text)
                return "";
            if (text.Contains('<') && text.Contains('>'))
            {
                var title = Regex.Match(text, @"<title>\s*(.*?)\s*</title>", RegexOptions.IgnoreCase | RegexOptions.Singleline);
                if (title.Success)
                    return WebUtility.HtmlDecode(title.Groups[1].Value.Trim());
                text = Regex.Replace(text, @"<[^>]+>", " ");
                text = WebUtility.HtmlDecode(text);
                text = Regex.Replace(text, @"\s+", " ").Trim();
            }
            return text[..Math.Min(500, text.Length)];
        }
    }

}
