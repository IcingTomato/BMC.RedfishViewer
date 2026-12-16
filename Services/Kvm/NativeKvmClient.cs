using System.Buffers.Binary;
using System.Net;
using System.Net.Http.Headers;
using System.Net.Security;
using System.Net.WebSockets;
using System.Security.Cryptography.X509Certificates;
using System.Text;
using System.Text.Json.Nodes;
using Windows.System;

namespace NVL72_RedfishViewer.Services.Kvm;

public sealed class NativeKvmClient : IAsyncDisposable
{
    private const int MaxMessageBytes = 64 * 1024 * 1024;
    private const int MaxFrameBytes = 32 * 1024 * 1024;
    private readonly RedfishClient _client;
    private readonly NativeKvmCodec _codec;
    private readonly CookieContainer _cookies = new();
    private readonly NativeKvmInput _input = new();
    private readonly MemoryStream _incoming = new();
    private readonly SemaphoreSlim _writeLock = new(1, 1);
    private int _incomingOffset;
    private X509Certificate2? _customCa;
    private HttpClient? _http;
    private ClientWebSocket? _socket;
    private CancellationTokenSource? _lifetime;
    private string? _csrf;
    private bool _validated;
    private bool _failed;
    private int _disconnectStarted;
    private bool _videoStarted;
    private bool _inputAllowed = true;
    private uint _inputSequence;

    public NativeKvmClient(RedfishClient client, NativeKvmCodec codec)
    {
        _client = client;
        _codec = codec;
    }

    public event EventHandler<NativeVideoFrame>? FrameReceived;
    public event EventHandler<string>? StateChanged;

    public async Task RunAsync(CancellationToken cancellationToken)
    {
        _lifetime = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        const int maxAttempts = 3;
        try
        {
            for (var attempt = 1; attempt <= maxAttempts; attempt++)
            {
                try
                {
                    if (attempt > 1)
                        StateChanged?.Invoke(this, $"Reconnecting ({attempt}/{maxAttempts})…");
                    using var handshakeTimeout = CancellationTokenSource.CreateLinkedTokenSource(_lifetime.Token);
                    handshakeTimeout.CancelAfter(TimeSpan.FromSeconds(Math.Max(45, _client.Settings.TimeoutSeconds)));
                    await ConnectAsync(handshakeTimeout.Token);
                    using var keepAlive = CancellationTokenSource.CreateLinkedTokenSource(_lifetime.Token);
                    var keepAliveTask = KeepAliveAsync(keepAlive.Token);
                    await ReadFramesAsync(_lifetime.Token);
                    await keepAliveTask;
                    return;
                }
                catch (Exception error) when (IsTransient(error) && attempt < maxAttempts && !cancellationToken.IsCancellationRequested)
                {
                    var delay = attempt == 1 ? 3 : 8;
                    StateChanged?.Invoke(this, $"Connection incomplete. Retrying in {delay} seconds ({attempt + 1}/{maxAttempts})…");
                    await DisconnectAsync();
                    await Task.Delay(TimeSpan.FromSeconds(delay), _lifetime.Token);
                }
            }
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
        }
        catch (Exception error)
        {
            _failed = true;
            var message = error is OperationCanceledException
                ? "Connection or handshake timed out. Make sure the BMC has finished booting."
                : error.Message;
            StateChanged?.Invoke(this, $"Native KVM connection failed: {message}");
        }
        finally
        {
            await DisconnectOnceAsync();
        }
    }

    private static bool IsTransient(Exception error) =>
        error is OperationCanceledException or HttpRequestException or WebSocketException or
            System.Net.Sockets.SocketException or IOException or TimeoutException;

    private async Task ConnectAsync(CancellationToken cancellationToken)
    {
        StateChanged?.Invoke(this, "Creating BMC session…");
        if (_client.Settings.CaFilePath is { Length: > 0 })
            _customCa = X509CertificateLoader.LoadCertificateFromFile(_client.Settings.CaFilePath);
        var handler = new HttpClientHandler
        {
            AllowAutoRedirect = false,
            UseCookies = true,
            CookieContainer = _cookies,
            AutomaticDecompression = DecompressionMethods.GZip | DecompressionMethods.Deflate,
            ServerCertificateCustomValidationCallback = (_, certificate, chain, errors) => ValidateCertificate(certificate, chain, errors)
        };
        _http = new HttpClient(handler, disposeHandler: true)
        {
            BaseAddress = _client.BaseUri,
            Timeout = TimeSpan.FromSeconds(_client.Settings.TimeoutSeconds)
        };
        _http.DefaultRequestHeaders.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        _http.DefaultRequestHeaders.UserAgent.ParseAdd("BMC-RedfishViewer-NativeKvm/1.2.0");

        using (var content = new FormUrlEncodedContent(
        [
            new KeyValuePair<string, string>("username", _client.Settings.UserName),
            new KeyValuePair<string, string>("password", _client.Settings.Password)
        ]))
        {
            using var response = await _http.PostAsync("/api/session", content, cancellationToken);
            var login = await ReadJsonAsync(response, cancellationToken);
            _csrf = login?["CSRFToken"]?.GetValue<string>();
            if (!response.IsSuccessStatusCode || string.IsNullOrWhiteSpace(_csrf))
                throw new InvalidDataException($"Web login failed (HTTP {(int)response.StatusCode})");
        }
        _http.DefaultRequestHeaders.Add("X-CSRFTOKEN", _csrf);
        StateChanged?.Invoke(this, "Requesting KVM video session token…");
        using var tokenResponse = await _http.GetAsync("/api/kvm/token", cancellationToken);
        var tokenData = await ReadJsonAsync(tokenResponse, cancellationToken);
        var token = tokenData?["token"]?.GetValue<string>();
        if (!tokenResponse.IsSuccessStatusCode || string.IsNullOrWhiteSpace(token))
            throw new InvalidDataException($"Failed to get KVM token (HTTP {(int)tokenResponse.StatusCode})");
        var clientIp = tokenData?["client_ip"]?.GetValue<string>() ?? "";
        var serverIp = tokenData?["server_ip"]?.GetValue<string>() ?? _client.BaseUri.Host;

        _socket = new ClientWebSocket();
        _socket.Options.Cookies = _cookies;
        _socket.Options.RemoteCertificateValidationCallback = (_, certificate, chain, errors) =>
            ValidateCertificate(certificate, chain, errors);
        _socket.Options.SetRequestHeader("Origin", _client.BaseUri.GetLeftPart(UriPartial.Authority));
        _socket.Options.SetRequestHeader("Authorization", CreateBasicAuthentication());
        _socket.Options.AddSubProtocol("binary");
        _socket.Options.AddSubProtocol("base64");
        var socketUri = new UriBuilder(_client.BaseUri)
        {
            Scheme = _client.BaseUri.Scheme == Uri.UriSchemeHttps ? "wss" : "ws",
            Path = "/kvm",
            Query = "",
            Fragment = ""
        }.Uri;
        StateChanged?.Invoke(this, "Connecting to native IVTP WebSocket…");
        await _socket.ConnectAsync(socketUri, cancellationToken);
        StateChanged?.Invoke(this, "WebSocket connected. Waiting for the BMC to accept the session…");

        var accepted = await ReceivePacketAsync(cancellationToken);
        if (accepted.Type != 23)
            throw new InvalidDataException($"Expected CONNECTION_ALLOWED, received {accepted.Type}");
        StateChanged?.Invoke(this, "Validating native KVM session…");
        var validation = BuildValidation(token, clientIp, serverIp);
        using (var handshake = new MemoryStream())
        {
            await WritePacketAsync(handshake, 58, null, 1);
            await WritePacketAsync(handshake, 18, validation, 1);
            await WritePacketAsync(handshake, 6, null, 0);
            await SendMessageAsync(handshake.ToArray(), WebSocketMessageType.Binary, cancellationToken);
        }

        while (true)
        {
            var packet = await ReceivePacketAsync(cancellationToken);
            if (packet.Type == 32)
            {
                HandleSharingPacket(packet);
                continue;
            }
            if (packet.Type == 19)
            {
                if (packet.Payload.Length == 0 || packet.Payload[0] != 1)
                    throw new InvalidDataException($"BMC rejected the video session ({Convert.ToHexString(packet.Payload)})");
                _validated = true;
                StateChanged?.Invoke(this, "Native KVM connected. Receiving video…");
                return;
            }
            if (packet.Type == 8)
                throw new InvalidDataException($"BMC closed the KVM session with status {packet.Status}");
        }
    }

    private async Task ReadFramesAsync(CancellationToken cancellationToken)
    {
        using var frame = new MemoryStream();
        while (!cancellationToken.IsCancellationRequested)
        {
            var packet = await ReceivePacketAsync(cancellationToken);
            switch (packet.Type)
            {
                case 25:
                    if (packet.Payload.Length < 2)
                        continue;
                    var fragment = BinaryPrimitives.ReadUInt16LittleEndian(packet.Payload);
                    if ((fragment & 0x7FFF) == 0)
                        frame.SetLength(0);
                    if (frame.Length + packet.Payload.Length - 2 > MaxFrameBytes)
                        throw new InvalidDataException("Video frame exceeds the allowed size");
                    if (frame.Length == 0 && !_videoStarted)
                    {
                        _videoStarted = true;
                        StateChanged?.Invoke(this, "Receiving native video fragments. Reassembling and decoding…");
                    }
                    frame.Write(packet.Payload, 2, packet.Payload.Length - 2);
                    var complete = (fragment & 0x8000) != 0;
                    if (frame.Length >= 86)
                    {
                        var compressedSize = BinaryPrimitives.ReadInt32LittleEndian(frame.GetBuffer().AsSpan(69, 4));
                        if (compressedSize < 0 || compressedSize > MaxFrameBytes)
                            throw new InvalidDataException($"Invalid declared video frame length: {compressedSize}");
                        complete |= frame.Length == compressedSize + 86;
                        if (frame.Length > compressedSize + 86)
                            throw new InvalidDataException("Video fragment exceeds the length declared in the frame header");
                    }
                    if (complete)
                    {
                        var encoded = frame.ToArray();
                        var decoded = await _codec.DecodeAsync(encoded, cancellationToken);
                        FrameReceived?.Invoke(this, decoded);
                        frame.SetLength(0);
                    }
                    break;
                case 9:
                    StateChanged?.Invoke(this, "BMC reports no video signal");
                    break;
                case 12 or 13 or 14 or 15:
                    StateChanged?.Invoke(this, $"Received keyboard/mouse encryption control packet: type {packet.Type}, status {packet.Status}");
                    break;
                case 32 or 50:
                    HandleSharingPacket(packet);
                    break;
                case 57:
                    await SendPacketAsync(57, null, 0, cancellationToken);
                    break;
                case 39:
                    await SendPacketAsync(11, null, 1, cancellationToken);
                    break;
                case 8:
                    throw new InvalidDataException($"BMC closed the KVM session with status {packet.Status}");
            }
        }
    }

    private void HandleSharingPacket(IvtpPacket packet)
    {
        var step = packet.Status & 0xFF;
        var answer = (packet.Status >> 8) & 0xFF;
        switch (step)
        {
            case 1:
                StateChanged?.Invoke(this, "Another client is requesting KVM control");
                break;
            case 2:
                StateChanged?.Invoke(this, "Another KVM session holds control. Waiting for permission…");
                break;
            case 4 when answer is 1 or 8:
                throw new InvalidDataException("KVM access was denied by the current session. Close the other viewer and try again.");
            case 4 when answer is 2 or 6:
                _inputAllowed = false;
                StateChanged?.Invoke(this, "KVM view-only access granted. Keyboard and mouse are disabled; close the other session to request control.");
                break;
            case 4 when answer is 0 or 3:
            case 6 when answer == 0:
                _inputAllowed = true;
                StateChanged?.Invoke(this, "KVM control granted");
                break;
        }
    }

    private byte[] BuildValidation(string token, string clientIp, string serverIp)
    {
        var body = new byte[438];
        PutFixed(body, 1, 129, token);
        PutFixed(body, 130, 65, clientIp);
        PutFixed(body, 195, 129, "domain/username");
        PutFixed(body, 324, 49, "00-00-00-00-00-00");
        PutFixed(body, 373, 65, serverIp);
        return body;
    }

    private static void PutFixed(byte[] target, int offset, int size, string value)
    {
        var bytes = Encoding.ASCII.GetBytes(value);
        if (bytes.Length > size)
            throw new InvalidDataException("KVM session field exceeds the protocol length limit");
        bytes.CopyTo(target, offset);
    }

    private async Task<IvtpPacket> ReceivePacketAsync(CancellationToken cancellationToken)
    {
        while (true)
        {
            if (_incoming.Length - _incomingOffset >= 8)
            {
                var buffer = _incoming.GetBuffer();
                var size = BinaryPrimitives.ReadUInt32LittleEndian(buffer.AsSpan(_incomingOffset + 2, 4));
                if (size > MaxMessageBytes)
                    throw new InvalidDataException("IVTP packet exceeds the allowed size");
                if (_incoming.Length - _incomingOffset >= size + 8)
                {
                    var type = BinaryPrimitives.ReadUInt16LittleEndian(buffer.AsSpan(_incomingOffset));
                    var status = BinaryPrimitives.ReadUInt16LittleEndian(buffer.AsSpan(_incomingOffset + 6, 2));
                    var payload = new byte[size];
                    if (size > 0)
                        Buffer.BlockCopy(buffer, _incomingOffset + 8, payload, 0, (int)size);
                    _incomingOffset += (int)size + 8;
                    if (_incomingOffset == _incoming.Length)
                    {
                        _incoming.SetLength(0);
                        _incomingOffset = 0;
                    }
                    else if (_incomingOffset >= 81920)
                    {
                        var remaining = (int)(_incoming.Length - _incomingOffset);
                        Buffer.BlockCopy(buffer, _incomingOffset, buffer, 0, remaining);
                        _incoming.SetLength(remaining);
                        _incomingOffset = 0;
                    }
                    return new IvtpPacket(type, status, payload);
                }
            }
            var chunk = await ReceiveMessageAsync(cancellationToken);
            _incoming.Position = _incoming.Length;
            _incoming.Write(chunk);
        }
    }

    private async Task<byte[]> ReceiveMessageAsync(CancellationToken cancellationToken)
    {
        if (_socket is null)
            throw new InvalidOperationException("KVM WebSocket is not connected");
        using var message = new MemoryStream();
        var buffer = new byte[81920];
        while (true)
        {
            var result = await _socket.ReceiveAsync(buffer, cancellationToken);
            if (result.MessageType == WebSocketMessageType.Close)
                throw new EndOfStreamException("BMC closed the WebSocket");
            if (message.Length + result.Count > MaxMessageBytes)
                throw new InvalidDataException("WebSocket message exceeds the allowed size");
            message.Write(buffer, 0, result.Count);
            if (!result.EndOfMessage)
                continue;
            return result.MessageType == WebSocketMessageType.Text
                ? Convert.FromBase64String(Encoding.ASCII.GetString(message.GetBuffer(), 0, (int)message.Length))
                : message.ToArray();
        }
    }

    private static async Task WritePacketAsync(Stream stream, ushort type, byte[]? payload, ushort status)
    {
        var header = new byte[8];
        BinaryPrimitives.WriteUInt16LittleEndian(header, type);
        BinaryPrimitives.WriteUInt32LittleEndian(header.AsSpan(2), (uint)(payload?.Length ?? 0));
        BinaryPrimitives.WriteUInt16LittleEndian(header.AsSpan(6), status);
        await stream.WriteAsync(header);
        if (payload is not null)
            await stream.WriteAsync(payload);
    }

    private async Task SendPacketAsync(ushort type, byte[]? payload, ushort status, CancellationToken cancellationToken)
    {
        using var packet = new MemoryStream();
        await WritePacketAsync(packet, type, payload, status);
        await SendMessageAsync(packet.ToArray(), WebSocketMessageType.Binary, cancellationToken);
    }

    private async Task SendMessageAsync(byte[] payload, WebSocketMessageType type, CancellationToken cancellationToken)
    {
        if (_socket is null)
            return;
        await _writeLock.WaitAsync(cancellationToken);
        try
        {
            if (_socket.State == WebSocketState.Open)
            {
                if (type == WebSocketMessageType.Binary &&
                    !string.Equals(_socket.SubProtocol, "binary", StringComparison.OrdinalIgnoreCase))
                {
                    payload = Encoding.ASCII.GetBytes(Convert.ToBase64String(payload));
                    type = WebSocketMessageType.Text;
                }
                await _socket.SendAsync(payload, type, true, cancellationToken);
            }
        }
        finally
        {
            _writeLock.Release();
        }
    }

    public async Task SendKeyAsync(VirtualKey key, bool down, CancellationToken cancellationToken = default)
    {
        if (!_validated || !_inputAllowed)
            return;
        var usb = _input.SetKey(key, down);
        var payload = _input.BuildKeyboardReport(usb, _inputSequence++);
        await SendMessageAsync(payload, WebSocketMessageType.Binary, cancellationToken);
    }

    public async Task SendMouseAsync(byte buttons, ushort x, ushort y, sbyte wheel, CancellationToken cancellationToken = default)
    {
        if (!_validated || !_inputAllowed)
            return;
        var payload = _input.BuildMouseReport(buttons, x, y, wheel, _inputSequence++);
        await SendMessageAsync(payload, WebSocketMessageType.Binary, cancellationToken);
    }

    private async Task KeepAliveAsync(CancellationToken cancellationToken)
    {
        using var timer = new PeriodicTimer(TimeSpan.FromSeconds(5));
        while (await timer.WaitForNextTickAsync(cancellationToken))
            await SendPacketAsync(57, null, 0, cancellationToken);
    }

    private async Task<JsonNode?> ReadJsonAsync(HttpResponseMessage response, CancellationToken cancellationToken)
    {
        var body = await response.Content.ReadAsStringAsync(cancellationToken);
        if (body.Length > 1024 * 1024)
            throw new InvalidDataException("BMC session response is too large");
        return string.IsNullOrWhiteSpace(body) ? null : JsonNode.Parse(body);
    }

    private string CreateBasicAuthentication() =>
        new AuthenticationHeaderValue("Basic", Convert.ToBase64String(
            Encoding.UTF8.GetBytes($"{_client.Settings.UserName}:{_client.Settings.Password}"))).ToString();

    private bool ValidateCertificate(X509Certificate? certificate, X509Chain? chain, SslPolicyErrors errors)
    {
        if (_client.Settings.Insecure)
            return true;
        if (certificate is null || errors.HasFlag(SslPolicyErrors.RemoteCertificateNameMismatch))
            return false;
        if (_customCa is null)
            return errors == SslPolicyErrors.None;
        using var customChain = new X509Chain();
        customChain.ChainPolicy.TrustMode = X509ChainTrustMode.CustomRootTrust;
        customChain.ChainPolicy.CustomTrustStore.Add(_customCa);
        customChain.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;
        using var copy = new X509Certificate2(certificate);
        return customChain.Build(copy);
    }

    private async Task DisconnectOnceAsync()
    {
        if (Interlocked.Exchange(ref _disconnectStarted, 1) != 0)
            return;
        await DisconnectAsync();
    }

    private async Task DisconnectAsync()
    {
        _validated = false;
        _videoStarted = false;
        _inputAllowed = true;
        _input.Reset();
        _incoming.SetLength(0);
        _incomingOffset = 0;
        if (_socket is not null)
        {
            try
            {
                if (_socket.State == WebSocketState.Open)
                {
                    using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(2));
                    await SendPacketAsync(8, null, 0, timeout.Token);
                    await _socket.CloseOutputAsync(WebSocketCloseStatus.NormalClosure, "Close KVM", timeout.Token);
                }
            }
            catch (Exception)
            {
            }
            _socket.Dispose();
            _socket = null;
        }
        if (_http is not null && !string.IsNullOrEmpty(_csrf))
        {
            try
            {
                using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(5));
                await _http.DeleteAsync("/api/session", timeout.Token);
            }
            catch (Exception)
            {
            }
        }
        _http?.Dispose();
        _http = null;
        _csrf = null;
        _customCa?.Dispose();
        _customCa = null;
        if (!_failed)
            StateChanged?.Invoke(this, "Native KVM disconnected");
    }

    public async ValueTask DisposeAsync()
    {
        try
        {
            await DisconnectOnceAsync();
        }
        catch (Exception)
        {
        }
        if (_lifetime is not null)
            await _lifetime.CancelAsync();
        if (_socket is not null && _socket.State == WebSocketState.Open)
            _socket.Abort();
        _lifetime?.Dispose();
        _writeLock.Dispose();
    }

    private sealed record IvtpPacket(ushort Type, ushort Status, byte[] Payload);
}
