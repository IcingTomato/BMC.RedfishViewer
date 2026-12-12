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
            Text = $"{action.Description}，确定继续吗？此操作可能中断业务，强制操作还可能导致数据丢失。",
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
            Title = $"确认{action.Label}",
            Content = content,
            PrimaryButtonText = "确认执行",
            CloseButtonText = "取消",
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
            Text = "这将重启 BMC 管理控制器，而不是服务器操作系统。BMC 会暂时离线，Redfish、KVM 和电源控制将不可用。确定继续吗？",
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
            Title = "确认重启 BMC",
            Content = content,
            PrimaryButtonText = "重启 BMC",
            CloseButtonText = "取消",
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
