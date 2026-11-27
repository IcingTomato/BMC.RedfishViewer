using System.Text.Json;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public sealed class SettingsService
{
    private static readonly JsonSerializerOptions JsonOptions = new() { WriteIndented = true };
    private readonly string _path = Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
        "NVL72.RedfishViewer", "settings.json");

    public ConnectionSettings Load()
    {
        try
        {
            if (!File.Exists(_path))
                return new ConnectionSettings();
            var settings = JsonSerializer.Deserialize<ConnectionSettings>(File.ReadAllText(_path), JsonOptions) ?? new ConnectionSettings();
            settings.Password = "";
            return settings;
        }
        catch (Exception error) when (error is IOException or JsonException or UnauthorizedAccessException)
        {
            return new ConnectionSettings();
        }
    }

    public void Save(ConnectionSettings settings)
    {
        var clone = settings.Clone();
        clone.Password = "";
        Directory.CreateDirectory(Path.GetDirectoryName(_path)!);
        File.WriteAllText(_path, JsonSerializer.Serialize(clone, JsonOptions));
    }
}
