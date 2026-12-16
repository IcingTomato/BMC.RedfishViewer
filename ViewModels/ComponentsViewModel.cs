using System.Collections.ObjectModel;
using System.Text.Json.Nodes;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.Controls;

namespace NVL72_RedfishViewer.ViewModels;

public sealed record ComponentCategory(string Key, string Label, MaterialIconKind Icon);

public sealed partial class ComponentsViewModel : PageViewModelBase
{
    private ComponentResult _result = new("system", [], []);
    private string _host = "";

    public ComponentsViewModel(AppSession session)
    {
        Session = session;
        SelectedCategory = Categories[0];
    }

    public AppSession Session { get; }
    public ObservableCollection<ComponentItem> Items { get; } = [];
    public ObservableCollection<string> ReadErrors { get; } = [];
    public IReadOnlyList<ComponentCategory> Categories { get; } =
    [
        new("system", "Computer System", MaterialIconKind.System), new("chassis", "Chassis", MaterialIconKind.Chassis),
        new("bmc", "BMC Management Controller", MaterialIconKind.Bmc), new("cpu", "CPU Processors", MaterialIconKind.Cpu),
        new("gpu", "GPU Processors", MaterialIconKind.Gpu), new("memory", "Memory / GPU Memory", MaterialIconKind.Memory),
        new("storage", "Storage", MaterialIconKind.Storage), new("network", "Network Interfaces", MaterialIconKind.Network),
        new("pcie", "PCIe Devices", MaterialIconKind.Pcie), new("bios", "BIOS", MaterialIconKind.Bios),
        new("fan", "Fans", MaterialIconKind.Fan), new("power", "Power", MaterialIconKind.Power),
        new("sensor", "Sensors", MaterialIconKind.Sensor), new("firmware", "Firmware Inventory", MaterialIconKind.Firmware),
        new("account", "Accounts", MaterialIconKind.Account), new("certificate", "Certificates", MaterialIconKind.Certificate),
        new("event", "Event Service", MaterialIconKind.Event), new("task", "Tasks", MaterialIconKind.Task)
    ];

    [ObservableProperty] public partial ComponentCategory SelectedCategory { get; set; }
    [ObservableProperty] public partial ComponentItem? SelectedItem { get; set; }
    [ObservableProperty] public partial string SearchText { get; set; } = "";
    [ObservableProperty] public partial double Limit { get; set; }

    partial void OnSearchTextChanged(string value) => ApplyFilter();

    public void ResetForHostChange()
    {
        _result = new(SelectedCategory.Key, [], []);
        _host = "";
        Items.Clear();
        ReadErrors.Clear();
        SelectedItem = null;
        ErrorMessage = "";
        ProgressMessage = "";
        StatusMessage = "";
    }

    public async Task LoadAsync(bool refresh = false)
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
            if (refresh)
                service.Reset();
            if (Limit < 0 || Limit != Math.Floor(Limit))
                throw new ArgumentException("The component limit must be a non-negative integer; 0 means all");
            _host = service.Client.Host;
            _result = await service.GetComponentAsync(SelectedCategory.Key, (int)Limit, cancellationToken);
            ApplyFilter();
            ReadErrors.Clear();
            foreach (var error in _result.Errors.Concat(service.DiscoveryErrors).Distinct())
                ReadErrors.Add(error);
            StatusMessage = $"{SelectedCategory.Label}: {_result.Items.Count} items; showing {Items.Count}";
        }, $"Reading {SelectedCategory.Label}…");
    }

    [RelayCommand]
    private async Task RefreshAsync() => await LoadAsync(true);

    [RelayCommand]
    private void OpenResource(ComponentItem? item)
    {
        if (item is not null && item.Url.Length > 0)
            NavigationService.RequestResource(item.Url);
    }

    [RelayCommand]
    private async Task ExportTextAsync()
    {
        if (_result.Key.Length == 0)
            return;
        var result = new ComponentResult(_result.Key, Items.ToArray(), ReadErrors.ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_{_result.Key}", ExportFormatter.Components(_host, result)))
            StatusMessage = "Components exported as UTF-8 text";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (Items.Count == 0)
            return;
        var array = new JsonArray(Items.Select(item => RedfishJson.Clone(item.Data)).ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_{_result.Key}", array.ToJsonString(new() { WriteIndented = true }), true))
            StatusMessage = "Raw component JSON exported";
    }

    private void ApplyFilter()
    {
        Items.Clear();
        var filtered = _result.Items.AsEnumerable();
        if (!string.IsNullOrWhiteSpace(SearchText))
        {
            var needle = SearchText.Trim();
            filtered = filtered.Where(item => $"{item.Name} {item.Summary} {item.Url}".Contains(needle, StringComparison.OrdinalIgnoreCase));
        }
        foreach (var item in filtered)
            Items.Add(item);
        SelectedItem = Items.FirstOrDefault();
        if (_result.Items.Count > 0)
            StatusMessage = $"{SelectedCategory.Label}: {_result.Items.Count} items; showing {Items.Count}";
    }
}
