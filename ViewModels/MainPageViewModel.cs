using CommunityToolkit.Mvvm.ComponentModel;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer.ViewModels;

public sealed class MainPageViewModel : ObservableObject
{
    public AppSession Session { get; } = App.Session;
}
