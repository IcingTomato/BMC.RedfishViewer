using System.Collections.ObjectModel;
using System.Text.Json.Nodes;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer.ViewModels;

public sealed record ResourceLink(string Name, string Url, string Description);

public sealed partial class ResourceBrowserViewModel : PageViewModelBase
{
    private readonly Stack<string> _history = new();
    private RedfishResource? _resource;
    private string _host = "";

    public ResourceBrowserViewModel(AppSession session, string initialPath = "/redfish/v1/")
    {
        Session = session;
        CurrentPath = initialPath;
    }

    public AppSession Session { get; }
    public ObservableCollection<PropertyRow> Properties { get; } = [];
    public ObservableCollection<ResourceLink> Links { get; } = [];

    [ObservableProperty] public partial string CurrentPath { get; set; }
    [ObservableProperty] public partial string ResourceTitle { get; set; } = "Redfish 资源";
    [ObservableProperty] public partial string ResourceUrl { get; set; } = "";
    [ObservableProperty] public partial string HttpStatus { get; set; } = "";
    [ObservableProperty] public partial string AllowMethods { get; set; } = "";
    [ObservableProperty] public partial string RawJson { get; set; } = "";
    [ObservableProperty] public partial bool HasResource { get; set; }
    [ObservableProperty] public partial bool HasClearLogAction { get; set; }
    [ObservableProperty] public partial string ClearLogTarget { get; set; } = "";

    public bool CanGoBack => _history.Count > 0;

    public async Task LoadAsync(string path, bool addHistory = true)
    {
        var previousUrl = _resource?.Url;
        var succeeded = false;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            _host = service.Client.Host;
            var resource = await service.Client.GetAsync(path, cancellationToken: cancellationToken);
            _resource = resource;
            CurrentPath = resource.Url;
            ResourceUrl = resource.Url;
            ResourceTitle = RedfishJson.ResourceName(resource.Data, resource.Url);
            HttpStatus = $"{(int)resource.Status} {resource.Status}";
            AllowMethods = resource.Header("Allow");
            RawJson = resource.Data is not null ? RedfishJson.RawJson(resource.Data) : resource.Text;
            BuildView(resource);
            HasResource = true;
            succeeded = true;
            StatusMessage = $"已读取 {ResourceTitle}：{Properties.Count} 个属性，{Links.Count} 个链接";
        }, $"正在读取 {path}…");
        if (succeeded && addHistory && !string.IsNullOrEmpty(previousUrl) && previousUrl != _resource?.Url)
        {
            _history.Push(previousUrl);
            OnPropertyChanged(nameof(CanGoBack));
        }
    }

    [RelayCommand]
    private async Task OpenEnteredPathAsync() => await LoadAsync(CurrentPath);

    [RelayCommand]
    private async Task RefreshAsync() => await LoadAsync(ResourceUrl.Length > 0 ? ResourceUrl : CurrentPath, false);

    public async Task OpenLinkAsync(ResourceLink? link)
    {
        if (link is not null)
            await LoadAsync(link.Url);
    }

    [RelayCommand]
    private async Task BackAsync()
    {
        if (_history.Count == 0)
            return;
        var path = _history.Pop();
        await LoadAsync(path, false);
        OnPropertyChanged(nameof(CanGoBack));
    }

    [RelayCommand]
    private async Task ExportTextAsync()
    {
        if (_resource is null)
            return;
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_resource", ExportFormatter.Resource(_host, _resource)))
            StatusMessage = "资源已导出为 UTF-8 文本";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (_resource?.Data is null)
            return;
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_resource", RedfishJson.RawJson(_resource.Data), true))
            StatusMessage = "资源原始 JSON 已导出";
    }

    public async Task ClearLogAsync()
    {
        if (_resource is null)
            return;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            await service.Client.ClearLogAsync(_resource, cancellationToken);
            StatusMessage = "日志已清除，正在刷新当前资源…";
            var resource = await service.Client.GetAsync(_resource.Url, refresh: true, cancellationToken: cancellationToken);
            _resource = resource;
            RawJson = resource.Data is not null ? RedfishJson.RawJson(resource.Data) : resource.Text;
            BuildView(resource);
            StatusMessage = "日志已清除并刷新";
        }, "正在清除日志…");
    }

    private void BuildView(RedfishResource resource)
    {
        Properties.Clear();
        Links.Clear();
        HasClearLogAction = false;
        ClearLogTarget = "";
        if (resource.Data is JsonObject obj)
        {
            if (RedfishJson.GetProperty(obj, "Members") is JsonArray members)
            {
                for (var index = 0; index < members.Count; index++)
                {
                    if (members[index] is not JsonObject member)
                        continue;
                    var url = RedfishJson.GetString(member, "@odata.id") ?? "";
                    if (url.Length > 0)
                        Links.Add(new ResourceLink(RedfishJson.ResourceName(member, url), url, $"成员 {index + 1}"));
                }
            }
            var next = RedfishJson.GetString(obj, "Members@odata.nextLink") ?? "";
            if (next.Length > 0)
                Links.Add(new ResourceLink("下一页", next, "Members@odata.nextLink"));
            foreach (var pair in obj)
            {
                if (pair.Key is "Members" or "Members@odata.nextLink" or "@odata.context" or "@odata.etag")
                    continue;
                if (pair.Key == "Actions" && pair.Value is JsonObject actions)
                {
                    Properties.Add(new PropertyRow("操作", "仅 ClearLog 可在确认后执行，其他 Action 不执行"));
                    foreach (var action in actions)
                    {
                        var target = RedfishJson.GetString(action.Value, "target") ?? "";
                        if (action.Key.EndsWith("LogService.ClearLog", StringComparison.OrdinalIgnoreCase) && target.Length > 0)
                        {
                            HasClearLogAction = true;
                            ClearLogTarget = target;
                        }
                        Properties.Add(new PropertyRow($"POST {action.Key}", target));
                        var info = RedfishJson.GetProperty(action.Value, "@Redfish.ActionInfo");
                        var infoLink = info is JsonObject ? RedfishJson.GetString(info, "@odata.id") ?? "" : info is JsonValue ? RedfishJson.ScalarText(info) : "";
                        if (infoLink.Length > 0)
                            Links.Add(new ResourceLink($"{action.Key} 参数说明", infoLink, "ActionInfo"));
                    }
                    continue;
                }
                var link = RedfishJson.GetString(pair.Value, "@odata.id") ?? "";
                if (link.Length > 0)
                {
                    Links.Add(new ResourceLink(RedfishJson.Translated(pair.Key), link, RedfishJson.ResourceName(pair.Value, link)));
                    if (pair.Value is JsonObject linkObject)
                    {
                        var remaining = new JsonObject(linkObject.Where(child => child.Key != "@odata.id").Select(child => new KeyValuePair<string, JsonNode?>(child.Key, child.Value?.DeepClone())));
                        foreach (var row in RedfishJson.Flatten(remaining, pair.Key))
                            Properties.Add(row);
                    }
                    continue;
                }
                foreach (var row in RedfishJson.Flatten(new JsonObject { [pair.Key] = pair.Value?.DeepClone() }))
                    Properties.Add(row);
            }
        }
        else if (resource.Data is JsonArray array)
        {
            foreach (var row in RedfishJson.Flatten(array))
                Properties.Add(row);
        }
        else if (resource.Text.Length > 0)
        {
            Properties.Add(new PropertyRow($"非 JSON 内容（{resource.ContentType}）", resource.Text));
        }
        else
        {
            Properties.Add(new PropertyRow("无可解析正文", resource.ContentType));
        }
    }
}
