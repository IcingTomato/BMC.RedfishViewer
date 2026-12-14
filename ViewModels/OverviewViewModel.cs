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
        new("On", "On", MaterialIconKind.PowerOn, "Power on the system"),
        new("GracefulShutdown", "Shutdown", MaterialIconKind.GracefulShutdown, "Shut down the system gracefully"),
        new("ForceOff", "Force Off", MaterialIconKind.ForceOff, "Power off the system immediately"),
        new("ForceRestart", "Restart", MaterialIconKind.ForceRestart, "Restart the system forcibly"),
        new("PowerCycle", "Power Cycle", MaterialIconKind.PowerCycle, "Power off and then power on the system")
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
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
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
            var selfManager = _owners.FirstOrDefault(owner => owner.Kind == "Managers" &&
                service.Client.MakeUri(owner.Url).AbsolutePath.Equals("/redfish/v1/Managers/Self", StringComparison.OrdinalIgnoreCase));
            JsonNode? managerData = selfManager?.Data;
            if (managerData is null)
            {
                try
                {
                    managerData = (await service.Client.GetAsync("/redfish/v1/Managers/Self", cancellationToken: cancellationToken, retries: 0)).Data;
                }
                catch (RedfishError)
                {
                }
            }
            if (managerData is not null)
            {
                var target = ActionTarget(managerData, "Manager.Reset");
                if (target.Length > 0)
                {
                    BmcResetTarget = target;
                    HasBmcReset = true;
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
                    RedfishJson.GetProperty(owner.Data, "PowerState") ?? "Unknown");
                Cards.Add(new OverviewCard(RedfishJson.RootLabels.GetValueOrDefault(owner.Kind, owner.Kind), owner.Name,
                    owner.Url, health, RedfishJson.SummaryPairs(owner.Data)));
            }
            ReadErrors.Clear();
            foreach (var error in service.DiscoveryErrors.Distinct())
                ReadErrors.Add(error);
            StatusMessage = $"Updated {_host}: {Cards.Count} resources";
        }, "Loading system, chassis, and BMC status…");
    }

    public async Task ResetPowerAsync(string resetType)
    {
        if (!HasPowerControl)
            return;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
            await service.Client.ResetSystemAsync(PowerResetTarget, resetType, cancellationToken);
            StatusMessage = $"Sent {resetType}. Refresh to confirm the actual power state.";
        }, $"Sending {resetType}…");
    }

    public async Task RestartBmcAsync()
    {
        if (!HasBmcReset)
            return;
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
            await service.Client.ResetManagerAsync(BmcResetTarget, cancellationToken);
            StatusMessage = "BMC restart accepted. The management connection may drop; refresh or reconnect later.";
        }, "Sending BMC ForceRestart…");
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
            StatusMessage = "Overview exported";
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
            StatusMessage = "Raw JSON exported";
    }

    [RelayCommand]
    private void OpenResource(OverviewCard? card)
    {
        if (card is not null)
            NavigationService.RequestResource(card.Url);
    }
}
