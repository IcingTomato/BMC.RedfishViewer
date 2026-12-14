using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Data;
using Microsoft.UI.Xaml.Media;

namespace NVL72_RedfishViewer.Converters;

public sealed class BoolToVisibilityConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) =>
        value is true ? Visibility.Visible : Visibility.Collapsed;

    public object ConvertBack(object value, Type targetType, object parameter, string language) => value is Visibility.Visible;
}

public sealed class InverseBoolToVisibilityConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) =>
        value is true ? Visibility.Collapsed : Visibility.Visible;

    public object ConvertBack(object value, Type targetType, object parameter, string language) => value is not Visibility.Visible;
}

public sealed class InverseBooleanConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) => value is not true;
    public object ConvertBack(object value, Type targetType, object parameter, string language) => value is not true;
}

public sealed class StringToVisibilityConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) =>
        value is string text && !string.IsNullOrWhiteSpace(text) ? Visibility.Visible : Visibility.Collapsed;

    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

public sealed class NullToVisibilityConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) =>
        value is null ? Visibility.Collapsed : Visibility.Visible;

    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

public sealed class CountToVisibilityConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) =>
        value is int count && count > 0 ? Visibility.Visible : Visibility.Collapsed;

    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

internal static class StatusBrushes
{
    public static Brush Get(object? value, bool background)
    {
        var text = value?.ToString() ?? "";
        var family = text.Contains("Critical", StringComparison.OrdinalIgnoreCase) || text.Contains("Fatal", StringComparison.OrdinalIgnoreCase) ||
                     text.Contains("critical", StringComparison.OrdinalIgnoreCase) || text.Contains("fatal", StringComparison.OrdinalIgnoreCase)
            ? "Error"
            : text.Contains("Warning", StringComparison.OrdinalIgnoreCase) || text.Contains("warning", StringComparison.OrdinalIgnoreCase)
                ? "Warning"
                : text.Contains("OK", StringComparison.OrdinalIgnoreCase) || text.Contains("enabled", StringComparison.OrdinalIgnoreCase) ||
                  text.Contains("ok", StringComparison.OrdinalIgnoreCase) || text.Contains("good", StringComparison.OrdinalIgnoreCase)
                    ? "Success"
                    : "Info";
        return Application.Current.Resources[$"{family}{(background ? "Background" : "Foreground")}Brush"] as Brush
            ?? new SolidColorBrush(Microsoft.UI.Colors.SlateGray);
    }

    public static Brush GetConnection(object? value, bool background) =>
        Application.Current.Resources[$"{(value is true ? "Success" : "Error")}{(background ? "Background" : "Foreground")}Brush"] as Brush
        ?? new SolidColorBrush(Microsoft.UI.Colors.SlateGray);
}

public sealed class HealthToBrushConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) => StatusBrushes.Get(value, true);
    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

public sealed class HealthTextToBrushConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) => StatusBrushes.Get(value, false);
    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

public sealed class ConnectionBrushConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) => StatusBrushes.GetConnection(value, true);
    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}

public sealed class ConnectionTextToBrushConverter : IValueConverter
{
    public object Convert(object value, Type targetType, object parameter, string language) => StatusBrushes.GetConnection(value, false);
    public object ConvertBack(object value, Type targetType, object parameter, string language) => throw new NotSupportedException();
}
