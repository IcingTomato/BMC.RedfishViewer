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
        new("system", "计算系统", MaterialIconKind.System), new("chassis", "机箱", MaterialIconKind.Chassis),
        new("bmc", "BMC 管理控制器", MaterialIconKind.Bmc), new("cpu", "CPU 处理器", MaterialIconKind.Cpu),
        new("gpu", "GPU 处理器", MaterialIconKind.Gpu), new("memory", "内存 / 显存", MaterialIconKind.Memory),
        new("storage", "存储", MaterialIconKind.Storage), new("network", "网络接口", MaterialIconKind.Network),
        new("pcie", "PCIe 设备", MaterialIconKind.Pcie), new("bios", "BIOS", MaterialIconKind.Bios),
        new("fan", "风扇", MaterialIconKind.Fan), new("power", "电源", MaterialIconKind.Power),
        new("sensor", "传感器", MaterialIconKind.Sensor), new("firmware", "固件清单", MaterialIconKind.Firmware),
        new("account", "账号", MaterialIconKind.Account), new("certificate", "证书", MaterialIconKind.Certificate),
        new("event", "事件服务", MaterialIconKind.Event), new("task", "任务", MaterialIconKind.Task)
    ];

    [ObservableProperty] public partial ComponentCategory SelectedCategory { get; set; }
    [ObservableProperty] public partial ComponentItem? SelectedItem { get; set; }
    [ObservableProperty] public partial string SearchText { get; set; } = "";
    [ObservableProperty] public partial double Limit { get; set; }

    partial void OnSearchTextChanged(string value) => ApplyFilter();

    public async Task LoadAsync(bool refresh = false)
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            if (refresh)
                service.Reset();
            if (Limit < 0 || Limit != Math.Floor(Limit))
                throw new ArgumentException("部件数量上限必须是非负整数，0 表示全部");
            _host = service.Client.Host;
            _result = await service.GetComponentAsync(SelectedCategory.Key, (int)Limit, cancellationToken);
            ApplyFilter();
            ReadErrors.Clear();
            foreach (var error in _result.Errors.Concat(service.DiscoveryErrors).Distinct())
                ReadErrors.Add(error);
            StatusMessage = $"{SelectedCategory.Label}：{_result.Items.Count} 项，当前显示 {Items.Count} 项";
        }, $"正在读取{SelectedCategory.Label}…");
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
            StatusMessage = "部件信息已导出为 UTF-8 文本";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (Items.Count == 0)
            return;
        var array = new JsonArray(Items.Select(item => RedfishJson.Clone(item.Data)).ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_{_result.Key}", array.ToJsonString(new() { WriteIndented = true }), true))
            StatusMessage = "部件原始 JSON 已导出";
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
            StatusMessage = $"{SelectedCategory.Label}：{_result.Items.Count} 项，当前显示 {Items.Count} 项";
    }
}
