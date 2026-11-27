namespace NVL72_RedfishViewer.Services;

public static class NavigationService
{
    public static event EventHandler<string>? ResourceRequested;

    public static void RequestResource(string url)
    {
        if (!string.IsNullOrWhiteSpace(url))
            ResourceRequested?.Invoke(null, url);
    }
}
