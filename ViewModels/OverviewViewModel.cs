using System.Collections.ObjectModel;
using System.Text.Json.Nodes;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.Controls;

namespace NVL72_RedfishViewer.ViewModels;

public sealed record OverviewCard(string Kind, string Name, string Url, string Health, IReadOnlyList<PropertyRow> Properties);
public sealed record PowerAction(string ResetType, string Label, MaterialIconKind Icon, string Description);

public sealed partial class OverviewViewModel : PageViewModelBase
{
    private RedfishResource? _rootResource;
    private IReadOnlyList<OwnerResource> _owners = [];
    private string _host = "";

    public OverviewViewModel(AppSession session) => Session = session;

    public AppSession Session { get; }
    public IReadOnlyList<PowerAction> PowerActions { get; } =
    [
        new("On", "开机", MaterialIconKind.PowerOn, "开启系统电源"),
        new("GracefulShutdown", "正常关机", MaterialIconKind.GracefulShutdown, "正常关闭系统电源"),
        new("ForceOff", "强制断电", MaterialIconKind.ForceOff, "立即强制断电"),
        new("ForceRestart", "强制重启", MaterialIconKind.ForceRestart, "强制重启系统"),
        new("PowerCycle", "电源循环", MaterialIconKind.PowerCycle, "断电后重新上电")
    ];
    [ObservableProperty] public partial bool HasPowerControl { get; set; }
    [ObservableProperty] public partial string PowerResetTarget { get; set; } = "";
    [ObservableProperty] public partial bool HasBmcReset { get; set; }
    [ObservableProperty] public partial string BmcResetTarget { get; set; } = "";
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
            HasPowerControl = false;
            PowerResetTarget = "";
            foreach (var owner in _owners.Where(owner => owner.Kind == "Systems"))
            {
                var target = ActionTarget(owner.Data, "ComputerSystem.Reset");
                if (target.Length > 0)
                {
                    PowerResetTarget = target;
                    HasPowerControl = true;
                    break;
                }
            }
            HasBmcReset = false;
            BmcResetTarget = "";
            foreach (var owner in _owners.Where(owner => owner.Kind == "Managers"))
            {
                var target = ActionTarget(owner.Data, "Manager.Reset");
                if (target.Length > 0)
                {
                    BmcResetTarget = target;
                    HasBmcReset = true;
                    break;
                }
            }
            if (!HasBmcReset)
            {
                try
                {
                    var manager = await service.Client.GetAsync("/redfish/v1/Managers/Self", cancellationToken: cancellationToken, retries: 0);
                    var target = ActionTarget(manager.Data, "Manager.Reset");
                    if (target.Length > 0)
                    {
                        BmcResetTarget = target;
                        HasBmcReset = true;
                    }
                }
                catch (RedfishError)
                {
                }
            }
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

    public async Task ResetPowerAsync(string resetType)
    {
        if (!HasPowerControl)
            return;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            await service.Client.ResetSystemAsync(PowerResetTarget, resetType, cancellationToken);
            StatusMessage = $"已发送 {resetType} 电源操作；请刷新确认实际状态";
        }, $"正在发送 {resetType} 电源操作…");
    }

    public async Task RestartBmcAsync()
    {
        if (!HasBmcReset)
            return;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            await service.Client.ResetManagerAsync(BmcResetTarget, cancellationToken);
            StatusMessage = "BMC 重启请求已接受；管理连接可能中断，请稍后刷新或重新连接";
        }, "正在发送 BMC ForceRestart 重启请求…");
    }

    private static string ActionTarget(JsonNode? data, string actionName)
    {
        if (RedfishJson.GetProperty(data, "Actions") is not JsonObject actions)
            return "";
        var action = actions.FirstOrDefault(pair => pair.Key.EndsWith(actionName, StringComparison.OrdinalIgnoreCase));
        return RedfishJson.GetString(action.Value, "target") ?? "";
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
