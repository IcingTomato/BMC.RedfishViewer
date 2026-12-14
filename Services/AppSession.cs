using System.Collections.Concurrent;
using System.Collections.ObjectModel;
using CommunityToolkit.Mvvm.ComponentModel;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public sealed partial class HostSession : ObservableObject
{
    [ObservableProperty]
    public partial bool IsOnline { get; set; }

    [ObservableProperty]
    public partial string Error { get; set; } = "";

    public required string Host { get; init; }
    public string UserName { get; init; } = "";
    public RedfishClient? Client { get; set; }
    public RedfishService? Service { get; set; }
    public string StatusText => IsOnline ? "Connected" : Error;
}

public sealed partial class AppSession : ObservableObject
{
    private HostSession? _selectedHost;

    public ObservableCollection<HostSession> Hosts { get; } = [];

    public HostSession? SelectedHost
    {
        get => _selectedHost;
        set
        {
            if (!SetProperty(ref _selectedHost, value))
                return;
            OnPropertyChanged(nameof(IsConnected));
            OnPropertyChanged(nameof(CurrentHostName));
            SelectedHostChanged?.Invoke(this, EventArgs.Empty);
        }
    }

    public bool IsConnected => SelectedHost?.IsOnline == true;
    public string CurrentHostName => SelectedHost?.Host ?? "Not connected";
    public RedfishService? CurrentService => SelectedHost?.Service;

    public event EventHandler? SelectedHostChanged;
    public event EventHandler? HostsChanged;

    public async Task ConnectAsync(
        ConnectionSettings settings,
        string hostInput,
        string? credentialFilePath,
        IProgress<ConnectionProgress>? progress = null,
        CancellationToken cancellationToken = default)
    {
        var credentials = string.IsNullOrWhiteSpace(credentialFilePath)
            ? null
            : await CredentialFileReader.ReadAsync(credentialFilePath, cancellationToken);
        var hosts = string.IsNullOrWhiteSpace(hostInput) && credentials is not null
            ? credentials.Keys.ToArray()
            : HostParser.Parse(hostInput).ToArray();
        if (credentials is null && string.IsNullOrEmpty(settings.Password))
            throw new ArgumentException("Enter the BMC password or choose a credential file");

        Disconnect();
        var created = new ConcurrentBag<HostSession>();
        using var semaphore = new SemaphoreSlim(Math.Max(1, settings.Workers));
        var completed = 0;
        var tasks = hosts.Select(async host =>
        {
            await semaphore.WaitAsync(cancellationToken);
            try
            {
                var hostSettings = settings.Clone();
                CredentialRecord? credential = null;
                credentials?.TryGetValue(HostParser.CanonicalHost(host), out credential);
                if (credential is not null && !string.IsNullOrEmpty(credential.UserName) && !string.IsNullOrEmpty(credential.Password))
                {
                    hostSettings.UserName = credential.UserName;
                    hostSettings.Password = credential.Password;
                }
                else if (credential is not null && !string.IsNullOrEmpty(credential.UserName) && !string.IsNullOrEmpty(settings.Password))
                {
                    hostSettings.UserName = credential.UserName;
                }
                else if (credentials is not null && string.IsNullOrEmpty(settings.Password))
                {
                    var message = credential is null
                        ? "The IP was not found in the credential file, and no global password was provided"
                        : $"Username or password is empty on line {credential.LineNumber} of the credential file";
                    var unavailable = new HostSession { Host = host, UserName = settings.UserName, Error = message };
                    created.Add(unavailable);
                    return unavailable;
                }

                var session = new HostSession { Host = host, UserName = hostSettings.UserName };
                created.Add(session);
                try
                {
                    var client = new RedfishClient(host, hostSettings);
                    session.Client = client;
                    session.Service = new RedfishService(client);
                    await session.Service.RootAsync(cancellationToken: cancellationToken);
                    session.IsOnline = true;
                }
                catch (Exception error) when (error is not OperationCanceledException)
                {
                    session.Error = error is RedfishError redfishError ? redfishError.ToString() : error.Message;
                    session.Client?.Dispose();
                    session.Client = null;
                    session.Service = null;
                }
                return session;
            }
            finally
            {
                semaphore.Release();
                var count = Interlocked.Increment(ref completed);
                progress?.Report(new ConnectionProgress(count, hosts.Length, host));
            }
        }).ToArray();

        try
        {
            var results = await Task.WhenAll(tasks);
            foreach (var result in results)
                Hosts.Add(result);
            SelectedHost = results.FirstOrDefault(host => host.IsOnline) ?? results.FirstOrDefault();
            HostsChanged?.Invoke(this, EventArgs.Empty);
        }
        catch
        {
            foreach (var session in created)
                session.Client?.Dispose();
            throw;
        }
    }

    public void Disconnect()
    {
        foreach (var host in Hosts)
            host.Client?.Dispose();
        Hosts.Clear();
        SelectedHost = null;
        HostsChanged?.Invoke(this, EventArgs.Empty);
    }
}
