using Avalonia.Controls;
using Avalonia.Interactivity;
using NVL72_RedfishViewer.ViewModels;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class ConnectionPage : UserControl
{
    public ConnectionPage() => InitializeComponent();

    private ConnectionViewModel? _viewModel;
    private ConnectionViewModel ViewModel => _viewModel ??= (ConnectionViewModel)DataContext!;

    private void RevealPasswordButton_Click(object? sender, RoutedEventArgs e)
    {
        var show = BmcPasswordBox.PasswordChar != '\0';
        BmcPasswordBox.PasswordChar = show ? '\0' : '●';
        RevealPasswordButton.Content = show ? "Hide" : "Show";
    }

    private async void ConnectButton_Click(object? sender, RoutedEventArgs e)
    {
        ViewModel.Password = BmcPasswordBox.Text ?? "";
        try
        {
            await ViewModel.ConnectAsync();
        }
        finally
        {
            BmcPasswordBox.Text = "";
            ViewModel.Password = "";
        }
    }
}
