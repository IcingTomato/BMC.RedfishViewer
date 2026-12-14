using System.Net;
using System.Net.Sockets;
using System.Numerics;
using System.Text.RegularExpressions;
using NVL72_RedfishViewer.Models;

namespace NVL72_RedfishViewer.Services;

public static class HostParser
{
    public const int MaxHosts = 4096;

    public static IReadOnlyList<string> Parse(string input)
    {
        var tokens = Regex.Split(input ?? "", @"[\s,]+").Where(token => token.Length > 0).ToArray();
        var hosts = new List<string>();
        var seen = new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        foreach (var token in tokens)
        {
            foreach (var host in Expand(token))
            {
                if (seen.Add(host))
                    hosts.Add(host);
                if (hosts.Count > MaxHosts)
                    throw new ArgumentException($"Host count exceeds {MaxHosts}");
            }
        }
        if (hosts.Count == 0)
            throw new ArgumentException("Enter at least one BMC address");
        return hosts;
    }

    public static string CanonicalHost(string host)
    {
        host = host.Trim();
        if (host.StartsWith('[') && host.EndsWith(']'))
            host = host[1..^1];
        return IPAddress.TryParse(host, out var address) ? address.ToString() : host.ToLowerInvariant();
    }

    public static string HostForUrl(string host) =>
        IPAddress.TryParse(host, out var address) && address.AddressFamily == AddressFamily.InterNetworkV6 ? $"[{address}]" : host;

    public static void ValidateSingleHost(string host)
    {
        if (host.Contains("://", StringComparison.Ordinal) || host.Contains('/'))
            throw new ArgumentException("Enter only an IP or hostname. Set the protocol and port in their own fields.");
        if (Uri.CheckHostName(host) == UriHostNameType.Unknown)
            throw new ArgumentException($"Cannot resolve host address: {host}");
    }

    private static IEnumerable<string> Expand(string token)
    {
        if (token.Contains('/'))
            return ExpandCidr(token);
        if (token.Contains('-'))
            return ExpandRange(token);
        var host = CanonicalHost(token);
        ValidateSingleHost(host);
        return [host];
    }

    private static IEnumerable<string> ExpandCidr(string token)
    {
        var parts = token.Split('/');
        if (parts.Length != 2 || !IPAddress.TryParse(parts[0], out var address) || !int.TryParse(parts[1], out var prefix))
            throw new ArgumentException($"Invalid CIDR address: {token}");
        var bits = address.AddressFamily == AddressFamily.InterNetwork ? 32 : address.AddressFamily == AddressFamily.InterNetworkV6 ? 128 : 0;
        if (bits == 0 || prefix < 0 || prefix > bits)
            throw new ArgumentException($"Invalid CIDR address: {token}");
        var hostBits = bits - prefix;
        var count = BigInteger.One << hostBits;
        EnsureSize(token, count);
        var ip = ToInteger(address);
        var mask = count - 1;
        var network = ip & ~mask;
        var broadcast = network + mask;
        var start = network;
        var end = broadcast;
        if ((address.AddressFamily == AddressFamily.InterNetwork && prefix <= 30) ||
            (address.AddressFamily == AddressFamily.InterNetworkV6 && prefix <= 126))
        {
            start++;
            end--;
        }
        return Enumerate(address, start, end);
    }

    private static IEnumerable<string> ExpandRange(string token)
    {
        var parts = token.Split('-', 2);
        if (!IPAddress.TryParse(parts[0], out var startAddress))
            throw new ArgumentException($"Invalid address range: {token}");
        var endText = parts[1];
        IPAddress? endAddress = null;
        if (!endText.Contains('.') && !endText.Contains(':'))
        {
            if (startAddress.AddressFamily != AddressFamily.InterNetwork || !int.TryParse(endText, out var last))
                throw new ArgumentException($"Shorthand ranges support IPv4 only: {token}");
            var startBytes = startAddress.GetAddressBytes();
            if (last < startBytes[3] || last > 255)
                throw new ArgumentException($"Invalid range end value: {token}");
            startBytes[3] = (byte)last;
            endAddress = new IPAddress(startBytes);
        }
        else if (!IPAddress.TryParse(endText, out endAddress))
        {
            throw new ArgumentException($"Invalid address range: {token}");
        }
        if (startAddress.AddressFamily != endAddress.AddressFamily)
            throw new ArgumentException($"Address range uses different IP versions: {token}");
        var start = ToInteger(startAddress);
        var end = ToInteger(endAddress);
        if (end < start)
            throw new ArgumentException($"Range end is earlier than range start: {token}");
        EnsureSize(token, end - start + 1);
        return Enumerate(startAddress, start, end);
    }

    private static IEnumerable<string> Enumerate(IPAddress address, BigInteger start, BigInteger end)
    {
        for (var value = start; value <= end; value++)
            yield return ToAddress(value, address.AddressFamily).ToString();
    }

    private static void EnsureSize(string token, BigInteger count)
    {
        if (count > MaxHosts)
            throw new ArgumentException($"Range {token} exceeds {MaxHosts} addresses");
    }

    private static BigInteger ToInteger(IPAddress address) =>
        new(address.GetAddressBytes(), isUnsigned: true, isBigEndian: true);

    private static IPAddress ToAddress(BigInteger value, AddressFamily family)
    {
        var size = family == AddressFamily.InterNetwork ? 4 : 16;
        var bytes = value.ToByteArray(isUnsigned: true, isBigEndian: true);
        if (bytes.Length < size)
            bytes = new byte[size - bytes.Length].Concat(bytes).ToArray();
        return new IPAddress(bytes);
    }
}
