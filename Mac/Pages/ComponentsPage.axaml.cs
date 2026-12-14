using Avalonia.Controls;
using Avalonia.Interactivity;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class ComponentsPage : UserControl
{
    private bool _loaded;

    public ComponentsPage() => InitializeComponent();

    private ComponentsViewModel? _viewModel;
    private ComponentsViewModel ViewModel => _viewModel ??= (ComponentsViewModel)DataContext!;

    private async void ComponentsPage_Loaded(object? sender, RoutedEventArgs e)
    {
        if (_loaded || !App.Session.IsConnected)
            return;
        _loaded = true;
        await ViewModel.LoadAsync();
    }

    private async void CategoryList_SelectionChanged(object? sender, SelectionChangedEventArgs e)
    {
        if (_loaded && App.Session.IsConnected)
            await ViewModel.LoadAsync();
    }

    private void OpenComponentResource_Click(object? sender, RoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedItem);
}
