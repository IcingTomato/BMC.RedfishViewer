using Avalonia.Controls;
using Avalonia.Interactivity;
using Avalonia.Media.Imaging;
using BMC.RedfishViewer.Mac.ViewModels;
using BMC.RedfishViewer.Mac.Pages;
using NVL72_RedfishViewer.Services;

namespace BMC.RedfishViewer.Mac;

public partial class MainWindow : Window
{
    public MainWindow()
    {
        InitializeComponent();
        DataContext = new MainWindowViewModel();
        var iconPath = Path.Combine(AppContext.BaseDirectory, "Assets", "AppIcon.png");
        if (File.Exists(iconPath))
            Icon = new WindowIcon(new Bitmap(iconPath));
    }

    private void HostSelectorComboBox_SelectionChanged(object? sender, SelectionChangedEventArgs e)
    {
        if (HostSelectorComboBox.SelectedItem is HostSession host)
            App.Session.SelectedHost = host;
    }

    private async void CreditsButton_Click(object? sender, RoutedEventArgs e)
    {
        var dialog = new ConfirmDialog
        {
            Title = "Credits",
            Message = "Github@IcingTomato\nhttps://github.com/IcingTomato\nhttps://icing.fun",
            PrimaryText = "Close",
            ShowCancel = false
        };
        await dialog.ShowDialog(this);
    }
}
