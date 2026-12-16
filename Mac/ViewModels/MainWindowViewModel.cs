using CommunityToolkit.Mvvm.ComponentModel;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.ViewModels;

public sealed partial class MainWindowViewModel : ObservableObject
{
    public MainWindowViewModel()
    {
        Session = App.Session;
        Connection = new ConnectionViewModel(Session);
        Overview = new OverviewViewModel(Session);
        Logs = new LogsViewModel(Session);
        Components = new ComponentsViewModel(Session);
        Resource = new ResourceBrowserViewModel(Session);
        Session.SelectedHostChanged += Session_SelectedHostChanged;
        NavigationService.ResourceRequested += NavigationService_ResourceRequested;
    }

    public AppSession Session { get; }
    public ConnectionViewModel Connection { get; }
    public OverviewViewModel Overview { get; }
    public LogsViewModel Logs { get; }
    public ComponentsViewModel Components { get; }
    public ResourceBrowserViewModel Resource { get; }
    public bool IsKvmSupported => OperatingSystem.IsWindows() && File.Exists(Path.Combine(AppContext.BaseDirectory, "Native", "KvmCodec.exe"));

    [ObservableProperty] public partial int SelectedIndex { get; set; }

    public string CurrentHostName => Session.IsConnected ? Session.CurrentHostName : "No BMC connected";

    private async void Session_SelectedHostChanged(object? sender, EventArgs e)
    {
        OnPropertyChanged(nameof(CurrentHostName));
        if (!Session.IsConnected)
            return;
        SelectedIndex = 1;
        Overview.HasPowerControl = false;
        Overview.HasBmcReset = false;
        await Overview.LoadAsync(true);
    }

    private async void NavigationService_ResourceRequested(object? sender, string url)
    {
        Resource.CurrentPath = url;
        SelectedIndex = 5;
        await Resource.LoadAsync(url);
    }
}
