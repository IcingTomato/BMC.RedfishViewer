using System.Collections.ObjectModel;
using System.Text.Json.Nodes;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer.ViewModels;

public sealed record OverviewCard(string Kind, string Name, string Url, string Health, IReadOnlyList<PropertyRow> Properties);

public sealed partial class OverviewViewModel : PageViewModelBase
{
    private RedfishResource? _rootResource;
    private IReadOnlyList<OwnerResource> _owners = [];
    private string _host = "";

    public OverviewViewModel(AppSession session) => Session = session;

    public AppSession Session { get; }
    public ObservableCollection<PropertyRow> RootProperties { get; } = [];
    public ObservableCollection<OverviewCard> Cards { get; } = [];
    public ObservableCollection<string> ReadErrors { get; } = [];
    public string RedfishVersion { get; private set; } = "";

    public async Task LoadAsync(bool refresh = false)
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            if (refresh)
                service.Reset();
            _host = service.Client.Host;
            _rootResource = await service.Client.GetAsync("/redfish/v1/", cancellationToken: cancellationToken);
            _owners = await service.OwnersAsync(cancellationToken: cancellationToken);
            RootProperties.Clear();
            foreach (var pair in RedfishJson.SummaryPairs(_rootResource.Data))
                RootProperties.Add(pair);
            Cards.Clear();
            foreach (var owner in _owners)
            {
                var health = RedfishJson.ScalarText(RedfishJson.GetProperty(RedfishJson.GetProperty(owner.Data, "Status"), "HealthRollup") ??
                    RedfishJson.GetProperty(RedfishJson.GetProperty(owner.Data, "Status"), "Health") ??
                    RedfishJson.GetProperty(owner.Data, "PowerState") ?? "未知");
                Cards.Add(new OverviewCard(RedfishJson.RootLabels.GetValueOrDefault(owner.Kind, owner.Kind), owner.Name,
                    owner.Url, health, RedfishJson.SummaryPairs(owner.Data)));
            }
            ReadErrors.Clear();
            foreach (var error in service.DiscoveryErrors.Distinct())
                ReadErrors.Add(error);
            StatusMessage = $"已更新 {_host}：{Cards.Count} 个系统资源";
        }, "正在汇总系统、机箱和 BMC 状态…");
    }

    [RelayCommand]
    private async Task RefreshAsync() => await LoadAsync(true);

    [RelayCommand]
    private async Task ExportTextAsync()
    {
        if (_rootResource is null)
            return;
        var content = ExportFormatter.Overview(_host, _rootResource, _owners, ReadErrors.ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_summary", content))
            StatusMessage = "整机摘要已导出";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (_rootResource is null)
            return;
        var data = new JsonObject
        {
            ["ServiceRoot"] = RedfishJson.Clone(_rootResource.Data),
            ["Resources"] = new JsonArray(_owners.Select(owner => (JsonNode?)new JsonObject
            {
                ["Kind"] = owner.Kind,
                ["Url"] = owner.Url,
                ["Data"] = RedfishJson.Clone(owner.Data)
            }).ToArray())
        };
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_summary", data.ToJsonString(new() { WriteIndented = true }), true))
            StatusMessage = "原始 JSON 已导出";
    }

    [RelayCommand]
    private void OpenResource(OverviewCard? card)
    {
        if (card is not null)
            NavigationService.RequestResource(card.Url);
    }
}
