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
                ProgressText = $"{value.Completed}/{value.Total}: {value.Host}";
            });
            await Session.ConnectAsync(settings, HostInput, CredentialFilePath, progress, cancellationToken);
            try { _settingsService.Save(settings); }
            catch (Exception error) when (error is IOException or UnauthorizedAccessException) { }
            var online = Session.Hosts.Count(host => host.IsOnline);
            StatusMessage = $"Connection complete: {online} online, {Session.Hosts.Count - online} failed";
            ProgressText = "";
            if (online == 0)
                ErrorMessage = "No BMC could be connected. Check the error for each host.";
        }, "Preparing connection…");
    }

    [RelayCommand]
    private void Disconnect()
    {
        Cancel();
        Session.Disconnect();
        StatusMessage = "Disconnected all hosts";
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
            throw new ArgumentException("Port must be between 1 and 65535");
        if (TimeoutSeconds <= 0)
            throw new ArgumentException("Timeout must be greater than 0 seconds");
        if (Retries < 0 || Workers < 1 || Workers > 64)
            throw new ArgumentException("Retries cannot be negative; concurrent hosts must be between 1 and 64");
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
