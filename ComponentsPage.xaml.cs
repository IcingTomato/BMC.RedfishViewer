using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class ComponentsPage : Page
{
    private bool _loaded;
    private bool _ready;

    public ComponentsViewModel ViewModel { get; } = new(App.Session);

    public ComponentsPage()
    {
        InitializeComponent();
        DataContext = ViewModel;
    }

    private async void ComponentsPage_Loaded(object sender, RoutedEventArgs e)
    {
        _ready = true;
        if (_loaded)
            return;
        _loaded = true;
        await ViewModel.LoadAsync();
    }

    private async void CategoryList_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_ready && ViewModel.SelectedCategory is not null)
            await ViewModel.LoadAsync();
    }

    private void OpenComponentResource_Click(object sender, RoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedItem);
}
