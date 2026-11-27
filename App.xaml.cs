using Microsoft.UI.Xaml;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer;

public partial class App : Application
{
    public static Window Window { get; private set; } = null!;
    public static Microsoft.UI.Dispatching.DispatcherQueue DispatcherQueue { get; private set; } = null!;
    public static AppSession Session { get; } = new();
    public static nint WindowHandle => WinRT.Interop.WindowNative.GetWindowHandle(Window);

    public App() => InitializeComponent();

    protected override void OnLaunched(LaunchActivatedEventArgs args)
    {
        Window = new MainWindow();
        DispatcherQueue = Microsoft.UI.Dispatching.DispatcherQueue.GetForCurrentThread();
        Window.Closed += (_, _) => Session.Disconnect();
        Window.Activate();
        ((MainWindow)Window).MaximizeToDisplay();
    }
}
