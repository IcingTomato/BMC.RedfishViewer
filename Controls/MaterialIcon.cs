using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;

namespace NVL72_RedfishViewer.Controls;

public enum MaterialIconKind
{
    Home,
    Settings,
    Logs,
    Components,
    Search,
    System,
    Chassis,
    Bmc,
    Cpu,
    Gpu,
    Memory,
    Storage,
    Network,
    Pcie,
    Bios,
    Fan,
    Power,
    Sensor,
    Firmware,
    Account,
    Certificate,
    Event,
    Task,
    Link,
    Eye,
    EyeOff,
    PowerOn,
    GracefulShutdown,
    ForceOff,
    ForceRestart,
    PowerCycle,
    Monitor
}

public sealed class MaterialIcon : BitmapIcon
{
    private static readonly Dictionary<MaterialIconKind, string> Files = new()
    {
        [MaterialIconKind.Home] = "home",
        [MaterialIconKind.Settings] = "cog",
        [MaterialIconKind.Logs] = "format-list-bulleted",
        [MaterialIconKind.Components] = "view-grid",
        [MaterialIconKind.Search] = "magnify",
        [MaterialIconKind.System] = "server",
        [MaterialIconKind.Chassis] = "desktop-tower",
        [MaterialIconKind.Bmc] = "cog-outline",
        [MaterialIconKind.Cpu] = "cpu-64-bit",
        [MaterialIconKind.Gpu] = "expansion-card",
        [MaterialIconKind.Memory] = "memory",
        [MaterialIconKind.Storage] = "harddisk",
        [MaterialIconKind.Network] = "lan",
        [MaterialIconKind.Pcie] = "expansion-card",
        [MaterialIconKind.Bios] = "chip",
        [MaterialIconKind.Fan] = "fan",
        [MaterialIconKind.Power] = "flash",
        [MaterialIconKind.Sensor] = "thermometer",
        [MaterialIconKind.Firmware] = "download",
        [MaterialIconKind.Account] = "account",
        [MaterialIconKind.Certificate] = "certificate",
        [MaterialIconKind.Event] = "bell",
        [MaterialIconKind.Task] = "check-circle",
        [MaterialIconKind.Link] = "link",
        [MaterialIconKind.Eye] = "eye",
        [MaterialIconKind.EyeOff] = "eye-off",
        [MaterialIconKind.PowerOn] = "power",
        [MaterialIconKind.GracefulShutdown] = "power-sleep",
        [MaterialIconKind.ForceOff] = "power-off",
        [MaterialIconKind.ForceRestart] = "restart",
        [MaterialIconKind.PowerCycle] = "autorenew",
        [MaterialIconKind.Monitor] = "monitor"
    };

    public static readonly DependencyProperty KindProperty = DependencyProperty.Register(
        nameof(Kind), typeof(MaterialIconKind), typeof(MaterialIcon),
        new PropertyMetadata(MaterialIconKind.System, OnKindChanged));

    public MaterialIconKind Kind
    {
        get => (MaterialIconKind)GetValue(KindProperty);
        set => SetValue(KindProperty, value);
    }

    private static void OnKindChanged(DependencyObject sender, DependencyPropertyChangedEventArgs args)
    {
        var icon = (MaterialIcon)sender;
        var kind = (MaterialIconKind)args.NewValue;
        icon.UriSource = new Uri(Path.Combine(AppContext.BaseDirectory, "Assets", "Material", $"{Files[kind]}.png"));
        icon.ShowAsMonochrome = true;
    }
}
