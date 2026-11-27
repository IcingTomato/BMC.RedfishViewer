using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using NVL72_RedfishViewer.Models;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer.ViewModels;

public sealed partial class ConnectionViewModel : PageViewModelBase
{
    private readonly SettingsService _settingsService = new();

    public ConnectionViewModel(AppSession session)
    {
        Session = session;
        var settings = _settingsService.Load();
        Scheme = settings.Scheme;
        Port = settings.Port;
        TimeoutSeconds = settings.TimeoutSeconds;
        Retries = settings.Retries;
        Workers = settings.Workers;
        Insecure = settings.Insecure;
        CaFilePath = settings.CaFilePath ?? "";
        UserName = settings.UserName;
    }

    public AppSession Session { get; }
    public IReadOnlyList<string> SchemeOptions { get; } = ["https", "http"];

    [ObservableProperty] public partial string HostInput { get; set; } = "";
    [ObservableProperty] public partial string UserName { get; set; } = "admin";
    [ObservableProperty] public partial string Password { get; set; } = "";
    [ObservableProperty] public partial string Scheme { get; set; } = "https";
    [ObservableProperty] public partial double Port { get; set; } = 443;
    [ObservableProperty] public partial double TimeoutSeconds { get; set; } = 15;
    [ObservableProperty] public partial double Retries { get; set; } = 2;
    [ObservableProperty] public partial double Workers { get; set; } = 4;
    [ObservableProperty] public partial bool Insecure { get; set; }
    [ObservableProperty] public partial string CaFilePath { get; set; } = "";
    [ObservableProperty] public partial string CredentialFilePath { get; set; } = "";
    [ObservableProperty] public partial string ProgressText { get; set; } = "";

    partial void OnSchemeChanged(string value)
    {
        if (Port is 80 or 443)
            Port = value == "https" ? 443 : 80;
    }

    public async Task ConnectAsync()
    {
        await RunOperationAsync(async cancellationToken =>
        {
            var settings = ValidateAndBuildSettings();
            var progress = new Progress<ConnectionProgress>(value =>
            {
                ProgressText = $"{value.Completed}/{value.Total}：{value.Host}";
            });
            await Session.ConnectAsync(settings, HostInput, CredentialFilePath, progress, cancellationToken);
            try { _settingsService.Save(settings); }
            catch (Exception error) when (error is IOException or UnauthorizedAccessException) { }
            var online = Session.Hosts.Count(host => host.IsOnline);
            StatusMessage = $"连接完成：{online} 台可用，{Session.Hosts.Count - online} 台失败";
            ProgressText = "";
            if (online == 0)
                ErrorMessage = "没有可连接的 BMC，请检查主机列表中的逐机错误";
        }, "正在准备连接…");
    }

    [RelayCommand]
    private void Disconnect()
    {
        Cancel();
        Session.Disconnect();
        StatusMessage = "已断开全部主机";
        ErrorMessage = "";
    }

    [RelayCommand]
    private async Task PickCaFileAsync()
    {
        var path = await ExportService.PickFileAsync([".pem", ".crt", ".cer", ".der"]);
        if (path is not null)
            CaFilePath = path;
    }

    [RelayCommand]
    private async Task PickCredentialFileAsync()
    {
        var path = await ExportService.PickFileAsync([".txt", ".csv"]);
        if (path is not null)
            CredentialFilePath = path;
    }

    [RelayCommand]
    private void ClearCredentialFile() => CredentialFilePath = "";

    private ConnectionSettings ValidateAndBuildSettings()
    {
        if (Port is < 1 or > 65535 || Port != Math.Floor(Port))
            throw new ArgumentException("端口必须在 1-65535 之间");
        if (TimeoutSeconds <= 0)
            throw new ArgumentException("请求超时必须大于 0 秒");
        if (Retries < 0 || Workers < 1 || Workers > 64)
            throw new ArgumentException("重试次数不能小于 0，并发数必须在 1-64 之间");
        return new ConnectionSettings
        {
            Scheme = Scheme,
            Port = (int)Port,
            TimeoutSeconds = TimeoutSeconds,
            Retries = (int)Retries,
            Workers = (int)Workers,
            Insecure = Insecure,
            CaFilePath = string.IsNullOrWhiteSpace(CaFilePath) ? null : CaFilePath,
            UserName = string.IsNullOrWhiteSpace(UserName) ? "admin" : UserName.Trim(),
            Password = Password
        };
    }
}
