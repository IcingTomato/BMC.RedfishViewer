using Windows.Storage;
using Windows.Storage.Pickers;

namespace NVL72_RedfishViewer.Services;

public static class ExportService
{
    public static async Task<bool> SaveTextAsync(string suggestedName, string content, bool json = false)
    {
        var picker = new FileSavePicker
        {
            SuggestedStartLocation = PickerLocationId.DocumentsLibrary,
            SuggestedFileName = suggestedName
        };
        if (json)
            picker.FileTypeChoices.Add("JSON files", new List<string> { ".json" });
        else
            picker.FileTypeChoices.Add("UTF-8 text", new List<string> { ".txt" });
        WinRT.Interop.InitializeWithWindow.Initialize(picker, App.WindowHandle);
        var file = await picker.PickSaveFileAsync();
        if (file is null)
            return false;
        await FileIO.WriteTextAsync(file, content);
        return true;
    }

    public static async Task<string?> PickFileAsync(IReadOnlyList<string> extensions)
    {
        var picker = new FileOpenPicker { SuggestedStartLocation = PickerLocationId.DocumentsLibrary };
        foreach (var extension in extensions)
            picker.FileTypeFilter.Add(extension);
        if (extensions.Count == 0)
            picker.FileTypeFilter.Add("*");
        WinRT.Interop.InitializeWithWindow.Initialize(picker, App.WindowHandle);
        var file = await picker.PickSingleFileAsync();
        return file?.Path;
    }
}
