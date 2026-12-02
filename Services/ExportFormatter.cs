using System.Text;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public static class ExportFormatter
{
    public static string Overview(string host, Models.RedfishResource rootResource, IReadOnlyList<OwnerResource> owners, IReadOnlyList<string> errors)
    {
        var text = new StringBuilder();
        text.AppendLine("BMC Redfish Viewer 摘要").AppendLine($"主机: {host}").AppendLine($"URL: {rootResource.Url}");
        foreach (var pair in RedfishJson.SummaryPairs(rootResource.Data))
            text.AppendLine($"{pair.Name}: {pair.Value}");
        foreach (var owner in owners)
        {
            text.AppendLine().AppendLine($"{RedfishJson.RootLabels.GetValueOrDefault(owner.Kind, owner.Kind)}/{owner.Name}");
            foreach (var pair in RedfishJson.SummaryPairs(owner.Data))
                text.AppendLine($"  {pair.Name}: {pair.Value}");
            text.AppendLine($"  资源: {owner.Url}");
        }
        AppendErrors(text, errors);
        return text.ToString();
    }

    public static string Logs(string host, string title, LogQueryResult result)
    {
        var text = new StringBuilder();
        text.AppendLine($"主机: {host}").AppendLine(title).AppendLine($"共 {result.Records.Count} 条日志（按时间倒序）");
        foreach (var record in result.Records)
        {
            text.AppendLine().AppendLine($"[{record.Timestamp}] [{record.Severity}] {record.Service.Name}/{record.EntryId}");
            text.AppendLine($"  消息: {record.Message}");
            if (record.MessageId.Length > 0)
                text.AppendLine($"  消息 ID: {record.MessageId}");
            if (record.Origin.Length > 0)
                text.AppendLine($"  来源: {record.Origin}");
            if (record.Resolution.Length > 0)
                text.AppendLine($"  建议: {record.Resolution}");
        }
        if (result.Records.Count == 0)
            text.AppendLine().AppendLine("没有匹配的日志条目。");
        AppendErrors(text, result.Errors);
        return text.ToString();
    }

    public static string Components(string host, ComponentResult result)
    {
        var text = new StringBuilder();
        text.AppendLine($"主机: {host}").AppendLine($"{RedfishJson.ComponentLabels[result.Key]}：共 {result.Items.Count} 项");
        for (var index = 0; index < result.Items.Count; index++)
        {
            var item = result.Items[index];
            text.AppendLine().AppendLine($"[{index + 1}] {item.Name}");
            if (item.Url.Length > 0)
                text.AppendLine($"  资源: {item.Url}");
            foreach (var pair in item.Properties)
                text.AppendLine($"  {pair.Name}: {pair.Value}");
        }
        if (result.Items.Count == 0)
            text.AppendLine().AppendLine("未发现该部件信息。");
        AppendErrors(text, result.Errors);
        return text.ToString();
    }

    public static string Resource(string host, Models.RedfishResource resource)
    {
        var text = new StringBuilder();
        text.AppendLine($"主机: {host}").AppendLine($"资源: {RedfishJson.ResourceName(resource.Data, resource.Url)}")
            .AppendLine($"URL: {resource.Url}").AppendLine($"HTTP: {(int)resource.Status}");
        var allow = resource.Header("Allow");
        if (allow.Length > 0)
            text.AppendLine($"允许方法: {allow}");
        if (resource.Data is not null)
        {
            foreach (var row in RedfishJson.Flatten(resource.Data, skip: new HashSet<string> { "@odata.context", "@odata.etag" }))
                text.AppendLine($"{row.Name}: {row.Value}");
            text.AppendLine().AppendLine("原始 JSON:").AppendLine(RedfishJson.RawJson(resource.Data));
        }
        else if (resource.Text.Length > 0)
        {
            text.AppendLine($"内容类型: {resource.ContentType}").AppendLine(resource.Text);
        }
        return text.ToString();
    }

    private static void AppendErrors(StringBuilder text, IReadOnlyList<string> errors)
    {
        if (errors.Count == 0)
            return;
        text.AppendLine().AppendLine("读取错误:");
        foreach (var error in errors)
            text.AppendLine($"- {error}");
    }
}
