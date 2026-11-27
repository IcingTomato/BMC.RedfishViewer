using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class OverviewPage : Page
{
    private bool _loaded;

    public OverviewViewModel ViewModel { get; } = new(App.Session);

    public OverviewPage()
    {
        InitializeComponent();
        DataContext = ViewModel;
    }

    private async void OverviewPage_Loaded(object sender, RoutedEventArgs e)
    {
        if (_loaded)
            return;
        _loaded = true;
        await ViewModel.LoadAsync();
    }

    private void OpenCardResource_Click(object sender, RoutedEventArgs e)
    {
        if (sender is Button { DataContext: OverviewCard card })
            ViewModel.OpenResourceCommand.Execute(card);
    }
}
