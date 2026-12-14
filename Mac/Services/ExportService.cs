using System.Text;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Platform.Storage;

namespace NVL72_RedfishViewer.Services;

public static class ExportService
{
    public static async Task<bool> SaveTextAsync(string suggestedName, string content, bool json = false)
    {
        if (GetWindow()?.StorageProvider is not { } storage)
            return false;
        var extension = json ? ".json" : ".txt";
        var file = await storage.SaveFilePickerAsync(new FilePickerSaveOptions
        {
            Title = "Export",
            SuggestedFileName = suggestedName + extension,
            DefaultExtension = extension,
            FileTypeChoices = [new FilePickerFileType(json ? "JSON files" : "UTF-8 text") { Patterns = ["*" + extension] }]
        });
        if (file is null)
            return false;
        await using var stream = await file.OpenWriteAsync();
        using var writer = new StreamWriter(stream, new UTF8Encoding(false));
        await writer.WriteAsync(content);
        return true;
    }

    public static async Task<string?> PickFileAsync(IEnumerable<string> extensions)
    {
        if (GetWindow()?.StorageProvider is not { } storage)
            return null;
        var files = await storage.OpenFilePickerAsync(new FilePickerOpenOptions
        {
            Title = "Choose file",
            AllowMultiple = false,
            FileTypeFilter = [new FilePickerFileType("Supported files") { Patterns = extensions.Select(extension => "*" + extension).ToArray() }]
        });
        return files.Count == 0 ? null : files[0].TryGetLocalPath();
    }

    private static Window? GetWindow() =>
        (Application.Current?.ApplicationLifetime as IClassicDesktopStyleApplicationLifetime)?.MainWindow;
}
