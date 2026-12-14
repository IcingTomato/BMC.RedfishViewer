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

    private async void PowerResetButton_Click(object sender, RoutedEventArgs e)
    {
        if (sender is not Button { Tag: PowerAction action })
            return;
        var content = new StackPanel { Spacing = 12 };
        content.Children.Add(new TextBlock
        {
            Text = $"{action.Description}. Continue? This may interrupt services. Forced actions can also cause data loss.",
            TextWrapping = TextWrapping.Wrap
        });
        content.Children.Add(new TextBlock
        {
            Text = ViewModel.PowerResetTarget,
            TextWrapping = TextWrapping.Wrap,
            Style = Application.Current.Resources["CaptionWrapTextBlockStyle"] as Style
        });
        var confirmation = await new ContentDialog
        {
            Title = $"Confirm {action.Label}",
            Content = content,
            PrimaryButtonText = "Confirm",
            CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Close,
            XamlRoot = XamlRoot
        }.ShowAsync();
        if (confirmation == ContentDialogResult.Primary)
            await ViewModel.ResetPowerAsync(action.ResetType);
    }

    private async void RestartBmcButton_Click(object sender, RoutedEventArgs e)
    {
        var content = new StackPanel { Spacing = 12 };
        content.Children.Add(new TextBlock
        {
            Text = "This restarts the BMC management controller, not the server operating system. The BMC will be temporarily offline, and Redfish, KVM, and power controls will be unavailable. Continue?",
            TextWrapping = TextWrapping.Wrap
        });
        content.Children.Add(new TextBlock
        {
            Text = ViewModel.BmcResetTarget,
            TextWrapping = TextWrapping.Wrap,
            Style = Application.Current.Resources["CaptionWrapTextBlockStyle"] as Style
        });
        var confirmation = await new ContentDialog
        {
            Title = "Confirm BMC Restart",
            Content = content,
            PrimaryButtonText = "Restart BMC",
            CloseButtonText = "Cancel",
            DefaultButton = ContentDialogButton.Close,
            XamlRoot = XamlRoot
        }.ShowAsync();
        if (confirmation == ContentDialogResult.Primary)
            await ViewModel.RestartBmcAsync();
    }

    private void OpenCardResource_Click(object sender, RoutedEventArgs e)
    {
        if (sender is Button { DataContext: OverviewCard card })
            ViewModel.OpenResourceCommand.Execute(card);
    }
}
