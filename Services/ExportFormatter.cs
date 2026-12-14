using System.Text;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public static class ExportFormatter
{
    public static string Overview(string host, Models.RedfishResource rootResource, IReadOnlyList<OwnerResource> owners, IReadOnlyList<string> errors)
    {
        var text = new StringBuilder();
        text.AppendLine("BMC Redfish Viewer Summary").AppendLine($"Host: {host}").AppendLine($"URL: {rootResource.Url}");
        foreach (var pair in RedfishJson.SummaryPairs(rootResource.Data))
            text.AppendLine($"{pair.Name}: {pair.Value}");
        foreach (var owner in owners)
        {
            text.AppendLine().AppendLine($"{RedfishJson.RootLabels.GetValueOrDefault(owner.Kind, owner.Kind)}/{owner.Name}");
            foreach (var pair in RedfishJson.SummaryPairs(owner.Data))
                text.AppendLine($"  {pair.Name}: {pair.Value}");
            text.AppendLine($"  Resource: {owner.Url}");
        }
        AppendErrors(text, errors);
        return text.ToString();
    }

    public static string Logs(string host, string title, LogQueryResult result)
    {
        var text = new StringBuilder();
        text.AppendLine($"Host: {host}").AppendLine(title).AppendLine($"{result.Records.Count} logs (newest first)");
        foreach (var record in result.Records)
        {
            text.AppendLine().AppendLine($"[{record.Timestamp}] [{record.Severity}] {record.Service.Name}/{record.EntryId}");
            text.AppendLine($"  Message: {record.Message}");
            if (record.MessageId.Length > 0)
                text.AppendLine($"  Message ID: {record.MessageId}");
            if (record.Origin.Length > 0)
                text.AppendLine($"  Source: {record.Origin}");
            if (record.Resolution.Length > 0)
                text.AppendLine($"  Recommended action: {record.Resolution}");
        }
        if (result.Records.Count == 0)
            text.AppendLine().AppendLine("No matching log entries.");
        AppendErrors(text, result.Errors);
        return text.ToString();
    }

    public static string Components(string host, ComponentResult result)
    {
        var text = new StringBuilder();
        text.AppendLine($"Host: {host}").AppendLine($"{RedfishJson.ComponentLabels[result.Key]}: {result.Items.Count} items");
        for (var index = 0; index < result.Items.Count; index++)
        {
            var item = result.Items[index];
            text.AppendLine().AppendLine($"[{index + 1}] {item.Name}");
            if (item.Url.Length > 0)
                text.AppendLine($"  Resource: {item.Url}");
            foreach (var pair in item.Properties)
                text.AppendLine($"  {pair.Name}: {pair.Value}");
        }
        if (result.Items.Count == 0)
            text.AppendLine().AppendLine("No components found.");
        AppendErrors(text, result.Errors);
        return text.ToString();
    }

    public static string Resource(string host, Models.RedfishResource resource)
    {
        var text = new StringBuilder();
        text.AppendLine($"Host: {host}").AppendLine($"Resource: {RedfishJson.ResourceName(resource.Data, resource.Url)}")
            .AppendLine($"URL: {resource.Url}").AppendLine($"HTTP: {(int)resource.Status}");
        var allow = resource.Header("Allow");
        if (allow.Length > 0)
            text.AppendLine($"Allowed methods: {allow}");
        if (resource.Data is not null)
        {
            foreach (var row in RedfishJson.Flatten(resource.Data, skip: new HashSet<string> { "@odata.context", "@odata.etag" }))
                text.AppendLine($"{row.Name}: {row.Value}");
            text.AppendLine().AppendLine("Raw JSON:").AppendLine(RedfishJson.RawJson(resource.Data));
        }
        else if (resource.Text.Length > 0)
        {
            text.AppendLine($"Content type: {resource.ContentType}").AppendLine(resource.Text);
        }
        return text.ToString();
    }

    private static void AppendErrors(StringBuilder text, IReadOnlyList<string> errors)
    {
        if (errors.Count == 0)
            return;
        text.AppendLine().AppendLine("Read errors:");
        foreach (var error in errors)
            text.AppendLine($"- {error}");
    }
}
