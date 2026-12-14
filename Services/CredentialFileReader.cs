using System.Net;
using System.Text;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public static class CredentialFileReader
{
    public static async Task<IReadOnlyDictionary<string, CredentialRecord>> ReadAsync(string path, CancellationToken cancellationToken = default)
    {
        var records = new Dictionary<string, CredentialRecord>(StringComparer.OrdinalIgnoreCase);
        var lines = await File.ReadAllLinesAsync(path, Encoding.UTF8, cancellationToken);
        for (var index = 0; index < lines.Length; index++)
        {
            var rawLine = lines[index];
            var line = rawLine.Trim();
            var lineNumber = index + 1;
            if (line.Length == 0 || line.StartsWith('#'))
                continue;
            string[] fields;
            if (line.Contains(','))
                fields = ParseCsv(line);
            else if (rawLine.Contains('\t'))
                fields = rawLine.Split('\t');
            else
                fields = SplitWhitespace(line);
            if (fields.Length > 3)
                throw new ArgumentException($"Line {lineNumber} of the credential file has more than 3 columns");
            fields = fields.Select(field => field.Trim()).Concat(Enumerable.Repeat("", 3)).Take(3).ToArray();
            var host = fields[0];
            if (new[] { "ip", "host", "hostname", "address", "地址" }.Contains(host, StringComparer.OrdinalIgnoreCase))
                continue;
            if (!IPAddress.TryParse(host, out var address))
                throw new ArgumentException($"Invalid IP on line {lineNumber} of the credential file: {host}");
            var key = address.ToString();
            var record = new CredentialRecord(key, fields[1], fields[2], lineNumber);
            if (records.TryGetValue(key, out var previous))
            {
                if (previous.UserName != record.UserName || previous.Password != record.Password)
                    throw new ArgumentException($"Conflicting credentials for {key} on lines {lineNumber} and {previous.LineNumber} of the credential file");
                continue;
            }
            records.Add(key, record);
        }
        if (records.Count == 0)
            throw new ArgumentException("The credential file contains no valid records");
        return records;
    }

    private static string[] SplitWhitespace(string line)
    {
        var first = line.IndexOfAny([' ', '\t']);
        if (first < 0)
            return [line];
        var secondStart = first;
        while (secondStart < line.Length && char.IsWhiteSpace(line[secondStart]))
            secondStart++;
        var second = secondStart < line.Length ? line.IndexOfAny([' ', '\t'], secondStart) : -1;
        if (second < 0)
            return [line[..first], line[secondStart..]];
        var thirdStart = second;
        while (thirdStart < line.Length && char.IsWhiteSpace(line[thirdStart]))
            thirdStart++;
        return [line[..first], line[secondStart..second], line[thirdStart..]];
    }

    private static string[] ParseCsv(string line)
    {
        var fields = new List<string>();
        var value = new StringBuilder();
        var quoted = false;
        for (var index = 0; index < line.Length; index++)
        {
            var character = line[index];
            if (character == '"')
            {
                if (quoted && index + 1 < line.Length && line[index + 1] == '"')
                {
                    value.Append('"');
                    index++;
                }
                else
                {
                    quoted = !quoted;
                }
            }
            else if (character == ',' && !quoted)
            {
                fields.Add(value.ToString());
                value.Clear();
            }
            else
            {
                value.Append(character);
            }
        }
        if (quoted)
            throw new ArgumentException("The credential file contains an unclosed CSV quote");
        fields.Add(value.ToString());
        return [.. fields];
    }
}
