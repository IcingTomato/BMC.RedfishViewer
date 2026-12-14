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
            Text = "This action cannot be undone. All entries in the current log service will be permanently deleted. Export a JSON backup first.",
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
            Title = "Confirm Log Clear",
            Content = content,
            PrimaryButtonText = "Clear Log",
            CloseButtonText = "Cancel",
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
