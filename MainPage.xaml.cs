using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Navigation;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.ViewModels;

namespace NVL72_RedfishViewer;

public sealed partial class MainPage : Page
{
    private bool _ready;
    private string _currentTag = "connection";

    public MainPageViewModel ViewModel { get; } = new();

    public MainPage()
    {
        InitializeComponent();
        NavigationService.ResourceRequested += NavigationService_ResourceRequested;
    }

    private void MainPage_Loaded(object sender, RoutedEventArgs e)
    {
        _ready = true;
        if (ContentFrame.Content is null)
            Navigate(ViewModel.Session.IsConnected ? "overview" : "connection", force: true);
    }

    private void MainPage_Unloaded(object sender, RoutedEventArgs e)
    {
        _ready = false;
        NavigationService.ResourceRequested -= NavigationService_ResourceRequested;
    }

    private void NavView_ItemInvoked(NavigationView sender, NavigationViewItemInvokedEventArgs args)
    {
        if (args.InvokedItemContainer?.Tag is string tag)
            Navigate(tag);
    }

    private void NavView_BackRequested(NavigationView sender, NavigationViewBackRequestedEventArgs args)
    {
        if (ContentFrame.CanGoBack)
            ContentFrame.GoBack();
    }

    private void NavigationService_ResourceRequested(object? sender, string url) => Navigate("resource", url, true);

    private async void CreditsButton_Click(object sender, RoutedEventArgs e)
    {
        var links = new StackPanel { Spacing = 12 };
        links.Children.Add(new TextBlock { Text = "Github@IcingTomato" });
        links.Children.Add(new HyperlinkButton
        {
            Content = "GitHub Profile",
            NavigateUri = new Uri("https://github.com/IcingTomato")
        });
        links.Children.Add(new HyperlinkButton
        {
            Content = "https://icing.fun",
            NavigateUri = new Uri("https://icing.fun")
        });
        await new ContentDialog
        {
            Title = "Credits",
            Content = links,
            CloseButtonText = "Close",
            XamlRoot = XamlRoot
        }.ShowAsync();
    }

    private void HostComboBox_SelectionChanged(object sender, SelectionChangedEventArgs e)
    {
        if (_ready && ViewModel.Session.SelectedHost is not null && _currentTag != "connection")
            Navigate(_currentTag, force: true);
    }

    private void Navigate(string tag, string? resourcePath = null, bool force = false)
    {
        if (!force && tag == _currentTag && ContentFrame.Content is not null)
            return;
        _currentTag = tag;
        var pageType = tag switch
        {
            "overview" => typeof(OverviewPage),
            "kvm" => typeof(KvmPage),
            "logs" => typeof(LogsPage),
            "components" => typeof(ComponentsPage),
            "resource" => typeof(ResourceBrowserPage),
            _ => typeof(ConnectionPage)
        };
        var parameter = pageType == typeof(ResourceBrowserPage) ? resourcePath ?? "/redfish/v1/" : null;
        ContentFrame.Navigate(pageType, parameter);
        foreach (var item in NavView.MenuItems.OfType<NavigationViewItem>())
        {
            if (item.Tag?.ToString() == tag)
            {
                NavView.SelectedItem = item;
                break;
            }
        }
    }

    private void ContentFrame_Navigated(object sender, NavigationEventArgs e)
    {
        _currentTag = e.SourcePageType.Name switch
        {
            nameof(OverviewPage) => "overview",
            nameof(KvmPage) => "kvm",
            nameof(LogsPage) => "logs",
            nameof(ComponentsPage) => "components",
            nameof(ResourceBrowserPage) => "resource",
            _ => "connection"
        };
    }
}
