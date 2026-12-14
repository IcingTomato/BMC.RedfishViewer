using Avalonia.Controls;

namespace BMC.RedfishViewer.Mac.Pages;

public static class DialogOwner
{
    public static Window? Get(Control control) => TopLevel.GetTopLevel(control) as Window;
}
