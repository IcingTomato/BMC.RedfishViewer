using System.Collections.ObjectModel;
using System.Globalization;
using System.Text.Json.Nodes;
using System.Text.RegularExpressions;
using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer.ViewModels;

public sealed record LogModeOption(string Label, string Value);

public sealed partial class LogsViewModel : PageViewModelBase
{
    private LogQueryResult _lastResult = new([], []);
    private string _host = "";

    public LogsViewModel(AppSession session)
    {
        Session = session;
        StatusMessage = "选择日志类型后查询；HGX 仅读取指定 EventLog";
    }

    public AppSession Session { get; }
    public ObservableCollection<LogService> LogServices { get; } = [];
    public ObservableCollection<LogRecord> Records { get; } = [];
    public ObservableCollection<string> ReadErrors { get; } = [];
    public IReadOnlyList<LogModeOption> ModeOptions { get; } =
        [new("IPMI SEL 日志", "sel"), new("HGX 日志", "hgx"), new("全部日志服务", "all")];
    public IReadOnlyList<string> SeverityOptions { get; } = ["全部级别", "严重", "致命", "警告", "信息", "正常", "未知"];

    [ObservableProperty] public partial int SelectedModeIndex { get; set; }
    [ObservableProperty] public partial LogService? SelectedService { get; set; }
    [ObservableProperty] public partial DateTimeOffset? ExactDate { get; set; }
    [ObservableProperty] public partial string ExactTimeText { get; set; } = "";
    [ObservableProperty] public partial DateTimeOffset? StartDate { get; set; }
    [ObservableProperty] public partial string StartTimeText { get; set; } = "";
    [ObservableProperty] public partial DateTimeOffset? EndDate { get; set; }
    [ObservableProperty] public partial string EndTimeText { get; set; } = "";
    [ObservableProperty] public partial string Duration { get; set; } = "";
    [ObservableProperty] public partial double Limit { get; set; } = 200;
    [ObservableProperty] public partial string SearchText { get; set; } = "";
    [ObservableProperty] public partial string SelectedSeverity { get; set; } = "全部级别";
    [ObservableProperty] public partial LogRecord? SelectedRecord { get; set; }

    public bool IsHgxMode => SelectedModeIndex == 1;
    public string HgxEntriesPath => RedfishService.HgxLogEntriesUrl;

    partial void OnSearchTextChanged(string value) => ApplyClientFilters();
    partial void OnSelectedSeverityChanged(string value) => ApplyClientFilters();
    async partial void OnSelectedModeIndexChanged(int value)
    {
        OnPropertyChanged(nameof(IsHgxMode));
        if (IsHgxMode)
        {
            if (Limit == 200)
                Limit = 50;
            SelectedService = null;
        }
        else if (LogServices.Count == 0)
        {
            await DiscoverServicesAsync();
        }
    }

    public async Task DiscoverServicesAsync(bool refresh = false)
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            if (refresh)
                service.Reset();
            var services = await service.LogServicesAsync(cancellationToken: cancellationToken);
            LogServices.Clear();
            foreach (var item in services)
                LogServices.Add(item);
            SelectedService = null;
            ReadErrors.Clear();
            foreach (var error in service.DiscoveryErrors.Distinct())
                ReadErrors.Add(error);
            StatusMessage = $"发现 {services.Count} 个日志服务，可选择类型后查询";
        }, "正在发现日志服务…");
    }

    public async Task QueryAsync()
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("请先在“连接”页面添加 BMC");
            var filter = BuildFilter();
            var mode = ModeOptions[Math.Clamp(SelectedModeIndex, 0, ModeOptions.Count - 1)].Value;
            _host = service.Client.Host;
            var progress = new Progress<LogProgress>(value => ProgressMessage = $"正在读取 {value.ServiceName}，已匹配 {value.Count} 条");
            _lastResult = await service.CollectLogsAsync(mode, filter, (int)Limit, IsHgxMode ? null : SelectedService?.Url, progress, cancellationToken);
            ApplyClientFilters();
            ReadErrors.Clear();
            var errors = IsHgxMode ? _lastResult.Errors : _lastResult.Errors.Concat(service.DiscoveryErrors);
            foreach (var error in errors.Distinct())
                ReadErrors.Add(error);
            StatusMessage = _lastResult.Errors.Count > 0 && _lastResult.Records.Count == 0
                ? "日志读取失败，无法判断是否有日志"
                : $"共 {_lastResult.Records.Count} 条匹配日志，当前显示 {Records.Count} 条";
        }, "正在读取日志，日志较多时可以取消…");
    }

    [RelayCommand]
    private async Task RefreshAsync()
    {
        if (IsHgxMode)
        {
            Session.CurrentService?.Client.ClearCache();
            await QueryAsync();
            return;
        }
        await DiscoverServicesAsync(true);
        if (string.IsNullOrEmpty(ErrorMessage))
            await QueryAsync();
    }

    [RelayCommand]
    private void ClearFilters()
    {
        ExactDate = null;
        ExactTimeText = "";
        StartDate = null;
        StartTimeText = "";
        EndDate = null;
        EndTimeText = "";
        Duration = "";
        SearchText = "";
        SelectedSeverity = "全部级别";
        SelectedService = null;
    }

    [RelayCommand]
    private void OpenResource(LogRecord? record)
    {
        if (record is not null && !string.IsNullOrEmpty(record.Url))
            NavigationService.RequestResource(record.Url);
    }

    [RelayCommand]
    private async Task ExportTextAsync()
    {
        if (_lastResult.Records.Count == 0)
            return;
        var result = new LogQueryResult(Records.ToArray(), ReadErrors.ToArray());
        var title = ModeOptions[Math.Clamp(SelectedModeIndex, 0, ModeOptions.Count - 1)].Label;
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_logs", ExportFormatter.Logs(_host, title, result)))
            StatusMessage = "日志已导出为 UTF-8 文本";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (Records.Count == 0)
            return;
        var array = new JsonArray(Records.Select(record => RedfishJson.Clone(record.Data)).ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_logs", array.ToJsonString(new() { WriteIndented = true }), true))
            StatusMessage = "日志原始 JSON 已导出";
    }

    private LogFilter BuildFilter()
    {
        if (Limit < 0 || Limit != Math.Floor(Limit))
            throw new ArgumentException("日志数量上限必须是非负整数，0 表示全部");
        var hasExact = ExactDate is not null || !string.IsNullOrWhiteSpace(ExactTimeText);
        var hasRange = StartDate is not null || EndDate is not null || !string.IsNullOrWhiteSpace(StartTimeText) ||
                       !string.IsNullOrWhiteSpace(EndTimeText) || !string.IsNullOrWhiteSpace(Duration);
        if (hasExact && hasRange)
            throw new ArgumentException("日期/时刻不能与开始/结束/时长同时使用");
        if ((StartDate is null && !string.IsNullOrWhiteSpace(StartTimeText)) ||
            (EndDate is null && !string.IsNullOrWhiteSpace(EndTimeText)))
            throw new ArgumentException("开始/结束时间需要配合对应日期");
        TimeOnly? clock = null;
        var includesSeconds = true;
        if (!string.IsNullOrWhiteSpace(ExactTimeText))
        {
            var text = ExactTimeText.Trim();
            includesSeconds = text.Count(character => character == ':') == 2;
            if (!TimeOnly.TryParseExact(text, includesSeconds ? "HH:mm:ss" : "HH:mm", CultureInfo.InvariantCulture, DateTimeStyles.None, out var parsed))
                throw new ArgumentException("时刻格式应为 HH:mm 或 HH:mm:ss");
            clock = parsed;
        }
        if (hasExact)
        {
            if (ExactDate is not null && clock is null)
            {
                var exactStart = ExactDate.Value.Date;
                return new LogFilter { Start = exactStart, End = exactStart.AddDays(1), EndExclusive = true };
            }
            return new LogFilter
            {
                ExactDate = ExactDate is null ? null : DateOnly.FromDateTime(ExactDate.Value.Date),
                Clock = clock,
                ClockIncludesSeconds = includesSeconds
            };
        }
        DateTimeOffset? start = StartDate is null ? null : Combine(StartDate.Value, ParseOptionalTime(StartTimeText) ?? TimeSpan.Zero);
        DateTimeOffset? end = null;
        var endExclusive = false;
        if (EndDate is not null)
        {
            end = Combine(EndDate.Value, ParseOptionalTime(EndTimeText) ?? TimeSpan.Zero);
            if (ParseOptionalTime(EndTimeText) is null)
            {
                end = end.Value.AddDays(1);
                endExclusive = true;
            }
        }
        if (!string.IsNullOrWhiteSpace(Duration))
        {
            if (start is not null && end is not null)
                throw new ArgumentException("时长只需配合开始或结束其中一个");
            var match = Regex.Match(Duration.Trim(), @"^(\d+(?:\.\d+)?)([smhdw])$", RegexOptions.IgnoreCase);
            if (!match.Success || !double.TryParse(match.Groups[1].Value, NumberStyles.Float, CultureInfo.InvariantCulture, out var amount) || amount <= 0)
                throw new ArgumentException("时长格式应为 30s、10m、2h、7d 或 1w，且必须大于 0");
            var unit = match.Groups[2].Value.ToLowerInvariant();
            var seconds = amount * (unit == "s" ? 1 : unit == "m" ? 60 : unit == "h" ? 3600 : unit == "d" ? 86400 : 604800);
            var duration = TimeSpan.FromSeconds(seconds);
            if (start is not null)
                end = start + duration;
            else if (end is not null)
                start = end - duration;
            else
            {
                end = DateTimeOffset.Now;
                start = end - duration;
            }
            endExclusive = false;
        }
        if (start is not null && end is not null && start > end)
            throw new ArgumentException("开始时间不能晚于结束时间");
        return new LogFilter { Start = start, End = end, EndExclusive = endExclusive };
    }

    private static TimeSpan? ParseOptionalTime(string text)
    {
        if (string.IsNullOrWhiteSpace(text))
            return null;
        if (TimeSpan.TryParseExact(text.Trim(), ["hh\\:mm", "hh\\:mm\\:ss"], CultureInfo.InvariantCulture, out var time))
            return time;
        throw new ArgumentException("开始/结束时间格式应为 HH:mm 或 HH:mm:ss");
    }

    private static DateTimeOffset Combine(DateTimeOffset date, TimeSpan time) => new(date.Date.Add(time), date.Offset);

    private void ApplyClientFilters()
    {
        Records.Clear();
        IEnumerable<LogRecord> filtered = _lastResult.Records;
        if (SelectedSeverity != "全部级别")
            filtered = filtered.Where(record => string.Equals(record.Severity, SelectedSeverity, StringComparison.OrdinalIgnoreCase));
        if (!string.IsNullOrWhiteSpace(SearchText))
        {
            var needle = SearchText.Trim();
            filtered = filtered.Where(record => $"{record.Timestamp} {record.Severity} {record.EntryId} {record.Message} {record.Service.DisplayName}"
                .Contains(needle, StringComparison.OrdinalIgnoreCase));
        }
        foreach (var record in filtered)
            Records.Add(record);
        SelectedRecord = Records.FirstOrDefault();
        StatusMessage = _lastResult.Records.Count == 0 ? "没有匹配的日志条目" : $"共 {_lastResult.Records.Count} 条匹配日志，当前显示 {Records.Count} 条";
    }
}
