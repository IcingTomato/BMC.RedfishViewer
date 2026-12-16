using Avalonia.Controls;
using Avalonia.Interactivity;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class ResourceBrowserPage : UserControl
{
    private bool _loaded;
    private bool _navigating;
    private HostSession? _loadedHost;

    public ResourceBrowserPage() => InitializeComponent();

    private ResourceBrowserViewModel? _viewModel;
    private ResourceBrowserViewModel ViewModel => _viewModel ??= (ResourceBrowserViewModel)DataContext!;

    private async void ResourceBrowserPage_Loaded(object? sender, RoutedEventArgs e)
    {
        if (_loaded && ReferenceEquals(_loadedHost, App.Session.SelectedHost) || !App.Session.IsConnected)
            return;
        _loaded = true;
        _loadedHost = App.Session.SelectedHost;
        ViewModel.ResetForHostChange();
        await ViewModel.LoadAsync(ViewModel.CurrentPath);
        ResourceList.SelectedItem = null;
    }

    private async void ResourceList_SelectionChanged(object? sender, SelectionChangedEventArgs e)
    {
        e.Handled = true;
        if (sender is ListBox busyList && ViewModel.IsBusy)
        {
            busyList.SelectedItem = null;
            return;
        }
        if (_navigating || sender is not ListBox { SelectedItem: ResourceLink link })
            return;
        _navigating = true;
        try
        {
            await ViewModel.OpenLinkAsync(link);
        }
        finally
        {
            if (sender is ListBox list)
                list.SelectedItem = null;
            _navigating = false;
        }
    }

    private async void ClearLogButton_Click(object? sender, RoutedEventArgs e)
    {
        var dialog = new ConfirmDialog
        {
            Title = "Confirm Log Clear",
            Message = "This action cannot be undone. All entries in the current log service will be permanently deleted. Export a JSON backup first.",
            Target = ViewModel.ClearLogTarget,
            PrimaryText = "Clear Log"
        };
        if (DialogOwner.Get(this) is { } owner)
            await dialog.ShowDialog(owner);
        if (dialog.Confirmed)
            await ViewModel.ClearLogAsync();
    }
}
