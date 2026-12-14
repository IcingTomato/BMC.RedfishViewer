using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Automation;
using Microsoft.UI.Xaml.Controls;
using NVL72_RedfishViewer.Controls;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class ConnectionPage : Page
{
    public ConnectionViewModel ViewModel { get; } = new(App.Session);

    public ConnectionPage() => InitializeComponent();

    private void RevealPasswordButton_Click(object sender, RoutedEventArgs e)
    {
        var show = BmcPasswordBox.PasswordRevealMode != PasswordRevealMode.Visible;
        BmcPasswordBox.PasswordRevealMode = show ? PasswordRevealMode.Visible : PasswordRevealMode.Hidden;
        RevealPasswordIcon.Kind = show ? MaterialIconKind.EyeOff : MaterialIconKind.Eye;
        RevealPasswordButton.SetValue(AutomationProperties.NameProperty, show ? "Hide password" : "Show password");
    }

    private async void ConnectButton_Click(object sender, RoutedEventArgs e)
    {
        ViewModel.Password = BmcPasswordBox.Password;
        try
        {
            await ViewModel.ConnectAsync();
        }
        finally
        {
            BmcPasswordBox.Password = "";
            ViewModel.Password = "";
        }
    }
}
