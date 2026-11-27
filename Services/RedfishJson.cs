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
        ["Id"] = "标识", ["Name"] = "名称", ["Description"] = "描述", ["Status"] = "状态",
        ["Health"] = "健康", ["HealthRollup"] = "综合健康", ["State"] = "状态", ["PowerState"] = "电源状态",
        ["Manufacturer"] = "制造商", ["Model"] = "型号", ["SerialNumber"] = "序列号", ["PartNumber"] = "部件号",
        ["SKU"] = "SKU", ["AssetTag"] = "资产标签", ["UUID"] = "UUID", ["Product"] = "产品", ["Vendor"] = "厂商", ["FirmwareVersion"] = "固件版本",
        ["Version"] = "版本", ["RedfishVersion"] = "Redfish 版本", ["ProcessorType"] = "处理器类型",
        ["Socket"] = "插槽", ["TotalCores"] = "核心数", ["TotalThreads"] = "线程数", ["MaxSpeedMHz"] = "最大频率",
        ["MemorySizeMiB"] = "内存容量", ["CapacityMiB"] = "容量", ["SpeedMHz"] = "频率", ["Created"] = "创建时间",
        ["EventTimestamp"] = "事件时间", ["Severity"] = "严重性", ["Message"] = "消息", ["MessageId"] = "消息 ID",
        ["EntryType"] = "条目类型", ["OriginOfCondition"] = "事件来源", ["Resolution"] = "处理建议",
        ["Reading"] = "读数", ["ReadingUnits"] = "单位", ["BandwidthPercent"] = "带宽利用率",
        ["CapacityUtilizationPercent"] = "容量利用率", ["OperatingSpeedMHz"] = "运行频率", ["LifeTime"] = "生命周期",
        ["UpperThresholdCritical"] = "严重上限",
        ["UpperThresholdFatal"] = "致命上限", ["LowerThresholdCritical"] = "严重下限", ["LowerThresholdFatal"] = "致命下限",
        ["LinkStatus"] = "链路状态", ["MACAddress"] = "MAC 地址", ["IPv4Addresses"] = "IPv4 地址",
        ["IPv6Addresses"] = "IPv6 地址", ["Address"] = "地址", ["SubnetMask"] = "子网掩码",
        ["Gateway"] = "网关", ["Enabled"] = "启用", ["UserName"] = "用户名", ["RoleId"] = "角色",
        ["Locked"] = "已锁定", ["Members"] = "成员", ["Actions"] = "操作"
    };

    private static readonly Dictionary<string, string> StatusWords = new()
    {
        ["OK"] = "正常", ["Good"] = "正常", ["Enabled"] = "启用", ["Disabled"] = "禁用",
        ["Absent"] = "不存在", ["StandbyOffline"] = "待机离线", ["StandbySpare"] = "待机备用",
        ["InTest"] = "测试中", ["Starting"] = "启动中", ["Updating"] = "更新中",
        ["UnavailableOffline"] = "离线不可用", ["Deferring"] = "延迟", ["Quiesced"] = "静默",
        ["Warning"] = "警告", ["Critical"] = "严重", ["Fatal"] = "致命", ["Informational"] = "信息",
        ["On"] = "开启", ["Off"] = "关闭"
    };

    public static readonly IReadOnlyDictionary<string, string> RootLabels = new Dictionary<string, string>
    {
        ["Systems"] = "计算系统", ["Chassis"] = "机箱与部件", ["Managers"] = "管理控制器",
        ["AccountService"] = "账号与权限", ["SessionService"] = "会话服务", ["EventService"] = "事件服务",
        ["TaskService"] = "任务服务", ["UpdateService"] = "更新与固件", ["CertificateService"] = "证书服务",
        ["Registries"] = "消息注册表", ["JsonSchemas"] = "JSON Schema", ["TelemetryService"] = "遥测服务",
        ["CompositionService"] = "组合服务", ["Cables"] = "线缆", ["Fabrics"] = "互连网络",
        ["Facilities"] = "设施", ["ResourceBlocks"] = "资源块", ["Storage"] = "存储服务", ["LicenseService"] = "许可证服务"
    };

    public static readonly IReadOnlyDictionary<string, string> ComponentLabels = new Dictionary<string, string>
    {
        ["system"] = "计算系统", ["chassis"] = "机箱", ["bmc"] = "BMC 管理控制器",
        ["cpu"] = "CPU 处理器", ["gpu"] = "GPU 处理器", ["memory"] = "内存 / 显存", ["storage"] = "存储",
        ["network"] = "网络接口", ["pcie"] = "PCIe 设备", ["bios"] = "BIOS", ["fan"] = "风扇",
        ["power"] = "电源", ["sensor"] = "传感器", ["firmware"] = "固件清单", ["account"] = "账号",
        ["certificate"] = "证书", ["event"] = "事件服务", ["task"] = "任务"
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
            return "无";
        if (node is not JsonValue value)
            return node.ToJsonString();
        if (node.GetValueKind() == JsonValueKind.True)
            return "是";
        if (node.GetValueKind() == JsonValueKind.False)
            return "否";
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
                rows.Add(new PropertyRow(DisplayPath(prefix), "空列表"));
            }
            else if (array.All(item => item is not JsonObject and not JsonArray))
            {
                rows.Add(new PropertyRow(DisplayPath(prefix), string.Join("、", array.Select(item => ScalarText(item, prefix)))));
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
            return Uri.UnescapeDataString(absolute.AbsolutePath.TrimEnd('/').Split('/').LastOrDefault() ?? "Redfish 资源");
        var path = url.TrimEnd('/');
        return string.IsNullOrEmpty(path) ? "Redfish 资源" : Uri.UnescapeDataString(path.Split('/').Last());
    }

    public static IReadOnlyList<PropertyRow> SummaryPairs(JsonNode? data)
    {
        if (data is not JsonObject obj)
            return [new PropertyRow("值", ScalarText(data))];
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
                pairs.Add(new PropertyRow("状态", string.Join("；", values)));
        }
        else if (status is not null)
        {
            pairs.Add(new PropertyRow("状态", ScalarText(status, "Status")));
        }
        if (pairs.Count == 0)
            pairs.AddRange(Flatten(obj).Take(8));
        return pairs;
    }

    public static string SummaryText(JsonNode? data) =>
        string.Join("；", SummaryPairs(data).Take(5).Select(pair => $"{pair.Name}={pair.Value}"));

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
