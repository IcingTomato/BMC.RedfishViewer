using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class LogsPage : Page
{
    public LogsViewModel ViewModel { get; } = new(App.Session);

    public LogsPage()
    {
        InitializeComponent();
        DataContext = ViewModel;
    }

    private async void QueryLogsButton_Click(object sender, RoutedEventArgs e) => await ViewModel.QueryAsync();

    private void RecordsList_DoubleTapped(object sender, DoubleTappedRoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedRecord);

    private void OpenLogResource_Click(object sender, RoutedEventArgs e) => ViewModel.OpenResourceCommand.Execute(ViewModel.SelectedRecord);
}
