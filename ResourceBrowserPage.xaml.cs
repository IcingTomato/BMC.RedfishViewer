using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Navigation;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class ResourceBrowserPage : Page
{
    private bool _loaded;
    private string _initialPath = "/redfish/v1/";

    public ResourceBrowserViewModel ViewModel { get; } = new(App.Session);

    public ResourceBrowserPage() => InitializeComponent();

    protected override void OnNavigatedTo(NavigationEventArgs e)
    {
        base.OnNavigatedTo(e);
        if (e.Parameter is string path && path.Length > 0)
            _initialPath = path;
    }

    private async void ResourceBrowserPage_Loaded(object sender, RoutedEventArgs e)
    {
        if (_loaded)
            return;
        _loaded = true;
        await ViewModel.LoadAsync(_initialPath);
    }

    private async void ClearLogButton_Click(object sender, RoutedEventArgs e)
    {
        var content = new StackPanel { Spacing = 12 };
        content.Children.Add(new TextBlock
        {
            Text = "此操作不可撤销，将清除当前日志服务中的全部记录。建议先导出 JSON 备份。",
            TextWrapping = TextWrapping.Wrap
        });
        content.Children.Add(new TextBlock
        {
            Text = ViewModel.ClearLogTarget,
            TextWrapping = TextWrapping.Wrap,
            Style = Application.Current.Resources["CaptionWrapTextBlockStyle"] as Style
        });
        var confirmation = await new ContentDialog
        {
            Title = "确认清除日志",
            Content = content,
            PrimaryButtonText = "确认清除",
            CloseButtonText = "取消",
            DefaultButton = ContentDialogButton.Close,
            XamlRoot = XamlRoot
        }.ShowAsync();
        if (confirmation == ContentDialogResult.Primary)
            await ViewModel.ClearLogAsync();
    }

    private async void ResourceList_ItemClick(object sender, ItemClickEventArgs e)
    {
        if (e.ClickedItem is ResourceLink link)
            await ViewModel.OpenLinkAsync(link);
    }
}
