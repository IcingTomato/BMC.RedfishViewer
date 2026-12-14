using Avalonia.Controls;
using Avalonia.Interactivity;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class LogsPage : UserControl
{
    private bool _loaded;

    public LogsPage() => InitializeComponent();

    private LogsViewModel? _viewModel;
    private LogsViewModel ViewModel => _viewModel ??= (LogsViewModel)DataContext!;

    private async void LogsPage_Loaded(object? sender, RoutedEventArgs e)
    {
        if (_loaded || !App.Session.IsConnected)
            return;
        _loaded = true;
        await ViewModel.DiscoverServicesAsync();
    }

    private async void QueryLogsButton_Click(object? sender, RoutedEventArgs e) => await ViewModel.QueryAsync();

    private void RecordsList_DoubleTapped(object? sender, RoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedRecord);

    private void OpenLogResource_Click(object? sender, RoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedRecord);
}
