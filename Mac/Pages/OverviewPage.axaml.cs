using Avalonia.Controls;
using Avalonia.Interactivity;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class OverviewPage : UserControl
{
    private bool _loaded;

    public OverviewPage() => InitializeComponent();

    private OverviewViewModel? _viewModel;
    private OverviewViewModel ViewModel => _viewModel ??= (OverviewViewModel)DataContext!;

    private async void OverviewPage_Loaded(object? sender, RoutedEventArgs e)
    {
        if (_loaded || !App.Session.IsConnected)
            return;
        _loaded = true;
        await ViewModel.LoadAsync();
    }

    private async void PowerResetButton_Click(object? sender, RoutedEventArgs e)
    {
        if (sender is not Button { Tag: PowerAction action })
            return;
        var dialog = new ConfirmDialog
        {
            Title = $"Confirm {action.Label}",
            Message = $"{action.Description}. Continue? This may interrupt services. Forced actions can also cause data loss.",
            Target = ViewModel.PowerResetTarget,
            PrimaryText = "Confirm"
        };
        if (DialogOwner.Get(this) is { } owner)
            await dialog.ShowDialog(owner);
        if (dialog.Confirmed)
            await ViewModel.ResetPowerAsync(action.ResetType);
    }

    private async void RestartBmcButton_Click(object? sender, RoutedEventArgs e)
    {
        var dialog = new ConfirmDialog
        {
            Title = "Confirm BMC Restart",
            Message = "This restarts the BMC management controller, not the server operating system. The BMC will be temporarily offline, and Redfish, KVM, and power controls will be unavailable. Continue?",
            Target = ViewModel.BmcResetTarget,
            PrimaryText = "Restart BMC"
        };
        if (DialogOwner.Get(this) is { } owner)
            await dialog.ShowDialog(owner);
        if (dialog.Confirmed)
            await ViewModel.RestartBmcAsync();
    }

    private void OpenCardResource_Click(object? sender, RoutedEventArgs e)
    {
        if (sender is Button { DataContext: OverviewCard card })
            ViewModel.OpenResourceCommand.Execute(card);
    }
}
