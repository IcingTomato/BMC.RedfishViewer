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
        StatusMessage = "Select a log type and query; HGX reads only the specified EventLog";
    }

    public AppSession Session { get; }
    public ObservableCollection<LogService> LogServices { get; } = [];
    public ObservableCollection<LogRecord> Records { get; } = [];
    public ObservableCollection<string> ReadErrors { get; } = [];
    public IReadOnlyList<LogModeOption> ModeOptions { get; } =
        [new("IPMI SEL", "sel"), new("HGX Logs", "hgx"), new("All Log Services", "all")];
    public IReadOnlyList<string> SeverityOptions { get; } = ["All", "Critical", "Fatal", "Warning", "Info", "OK", "Unknown"];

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
    [ObservableProperty] public partial string SelectedSeverity { get; set; } = "All";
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

    public void ResetForHostChange()
    {
        _lastResult = new([], []);
        _host = "";
        LogServices.Clear();
        Records.Clear();
        ReadErrors.Clear();
        SelectedService = null;
        SelectedRecord = null;
        ErrorMessage = "";
        ProgressMessage = "";
        StatusMessage = "Select a log type and query; HGX reads only the specified EventLog";
    }

    public async Task DiscoverServicesAsync(bool refresh = false)
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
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
            StatusMessage = $"Discovered {services.Count} log services. Select a type and query.";
        }, "Discovering log services…");
    }

    public async Task QueryAsync()
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var service = Session.CurrentService ?? throw new InvalidOperationException("Connect to a BMC on the Connection page first");
            var filter = BuildFilter();
            var mode = ModeOptions[Math.Clamp(SelectedModeIndex, 0, ModeOptions.Count - 1)].Value;
            _host = service.Client.Host;
            var progress = new Progress<LogProgress>(value => ProgressMessage = $"Reading {value.ServiceName}; {value.Count} matches so far");
            _lastResult = await service.CollectLogsAsync(mode, filter, (int)Limit, IsHgxMode ? null : SelectedService?.Url, progress, cancellationToken);
            ApplyClientFilters();
            ReadErrors.Clear();
            var errors = IsHgxMode ? _lastResult.Errors : _lastResult.Errors.Concat(service.DiscoveryErrors);
            foreach (var error in errors.Distinct())
                ReadErrors.Add(error);
            StatusMessage = _lastResult.Errors.Count > 0 && _lastResult.Records.Count == 0
                ? "Logs could not be read. Cannot determine whether any logs exist."
                : $"{_lastResult.Records.Count} matching logs; showing {Records.Count}";
        }, "Reading logs. You can cancel a large query…");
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
        SelectedSeverity = "All";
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
            StatusMessage = "Logs exported as UTF-8 text";
    }

    [RelayCommand]
    private async Task ExportJsonAsync()
    {
        if (Records.Count == 0)
            return;
        var array = new JsonArray(Records.Select(record => RedfishJson.Clone(record.Data)).ToArray());
        if (await ExportService.SaveTextAsync($"nvl72_{SafeFileHost(_host)}_logs", array.ToJsonString(new() { WriteIndented = true }), true))
            StatusMessage = "Raw log JSON exported";
    }

    private LogFilter BuildFilter()
    {
        if (Limit < 0 || Limit != Math.Floor(Limit))
            throw new ArgumentException("The log limit must be a non-negative integer; 0 means all");
        var hasExact = ExactDate is not null || !string.IsNullOrWhiteSpace(ExactTimeText);
        var hasRange = StartDate is not null || EndDate is not null || !string.IsNullOrWhiteSpace(StartTimeText) ||
                       !string.IsNullOrWhiteSpace(EndTimeText) || !string.IsNullOrWhiteSpace(Duration);
        if (hasExact && hasRange)
            throw new ArgumentException("Exact date/time cannot be combined with start, end, or duration");
        if ((StartDate is null && !string.IsNullOrWhiteSpace(StartTimeText)) ||
            (EndDate is null && !string.IsNullOrWhiteSpace(EndTimeText)))
            throw new ArgumentException("Start/end times require their corresponding dates");
        TimeOnly? clock = null;
        var includesSeconds = true;
        if (!string.IsNullOrWhiteSpace(ExactTimeText))
        {
            var text = ExactTimeText.Trim();
            includesSeconds = text.Count(character => character == ':') == 2;
            if (!TimeOnly.TryParseExact(text, includesSeconds ? "HH:mm:ss" : "HH:mm", CultureInfo.InvariantCulture, DateTimeStyles.None, out var parsed))
                throw new ArgumentException("Time must use HH:mm or HH:mm:ss");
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
                throw new ArgumentException("Specify duration with either start or end, not both");
            var match = Regex.Match(Duration.Trim(), @"^(\d+(?:\.\d+)?)([smhdw])$", RegexOptions.IgnoreCase);
            if (!match.Success || !double.TryParse(match.Groups[1].Value, NumberStyles.Float, CultureInfo.InvariantCulture, out var amount) || amount <= 0)
                throw new ArgumentException("Duration must be 30s, 10m, 2h, 7d, or 1w and greater than zero");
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
            throw new ArgumentException("Start time cannot be later than end time");
        return new LogFilter { Start = start, End = end, EndExclusive = endExclusive };
    }

    private static TimeSpan? ParseOptionalTime(string text)
    {
        if (string.IsNullOrWhiteSpace(text))
            return null;
        if (TimeSpan.TryParseExact(text.Trim(), ["hh\\:mm", "hh\\:mm\\:ss"], CultureInfo.InvariantCulture, out var time))
            return time;
        throw new ArgumentException("Start/end times must use HH:mm or HH:mm:ss");
    }

    private static DateTimeOffset Combine(DateTimeOffset date, TimeSpan time) => new(date.Date.Add(time), date.Offset);

    private void ApplyClientFilters()
    {
        Records.Clear();
        IEnumerable<LogRecord> filtered = _lastResult.Records;
        if (SelectedSeverity != "All")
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
        StatusMessage = _lastResult.Records.Count == 0 ? "No matching log entries" : $"{_lastResult.Records.Count} matching logs; showing {Records.Count}";
    }
}
