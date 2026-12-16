using System.Diagnostics;
using System.Runtime.InteropServices;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Input;
using Avalonia.Interactivity;
using Avalonia.Media.Imaging;
using Avalonia.Platform;
using Avalonia.Threading;
using BMC.RedfishViewer.Mac.Kvm;
using NVL72_RedfishViewer.Services;
using NVL72_RedfishViewer.Services.Kvm;
using Windows.System;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class KvmPage : UserControl
{
    private readonly SemaphoreSlim _lifetimeLock = new(1, 1);
    private readonly SemaphoreSlim _mouseLock = new(1, 1);
    private readonly HashSet<VirtualKey> _keysDown = [];
    private readonly Stopwatch _mouseClock = Stopwatch.StartNew();
    private NativeKvmClient? _client;
    private NativeKvmCodec? _codec;
    private CancellationTokenSource? _cancellation;
    private Task? _runTask;
    private WriteableBitmap? _bitmap;
    private NativeVideoFrame? _pendingFrame;
    private bool _loaded;
    private HostSession? _loadedHost;
    private bool _closing;
    private int _renderScheduled;
    private int _frameWidth;
    private int _frameHeight;
    private byte _mouseButtons;
    private ushort _mouseX;
    private ushort _mouseY;
    private bool _hasMousePosition;

    public KvmPage() => InitializeComponent();

    private async void KvmPage_Loaded(object? sender, RoutedEventArgs e)
    {
        await StartClientAsync();
    }

    private async void KvmPage_Unloaded(object? sender, RoutedEventArgs e)
    {
        await StopClientAsync();
    }

    private async void ReconnectButton_Click(object? sender, RoutedEventArgs e)
    {
        await StopClientAsync();
        await StartClientAsync();
    }

    private async Task StartClientAsync()
    {
        await _lifetimeLock.WaitAsync();
        try
        {
            if (_loaded && ReferenceEquals(_loadedHost, App.Session.SelectedHost))
                return;
            _loaded = true;
            _loadedHost = App.Session.SelectedHost;
            await StopClientCoreAsync();
            _closing = false;
            StatusText.Text = "Initializing native KVM…";
            var client = App.Session.SelectedHost?.Client;
            if (client is null)
            {
                StatusText.Text = "Connect to a BMC on the Connection & Hosts page first";
                return;
            }
            try
            {
                _codec = new NativeKvmCodec();
                _client = new NativeKvmClient(client, _codec);
                _client.FrameReceived += Client_FrameReceived;
                _client.StateChanged += Client_StateChanged;
                _cancellation = new CancellationTokenSource();
                _runTask = _client.RunAsync(_cancellation.Token);
            }
            catch (Exception error)
            {
                StatusText.Text = $"Native KVM initialization failed: {error.Message}";
            }
        }
        finally
        {
            _lifetimeLock.Release();
        }
    }

    private async Task StopClientAsync()
    {
        await _lifetimeLock.WaitAsync();
        try
        {
            _loaded = false;
            await StopClientCoreAsync();
        }
        finally
        {
            _lifetimeLock.Release();
        }
    }

    private async Task StopClientCoreAsync()
    {
        _closing = true;
        _pendingFrame = null;
        _keysDown.Clear();
        _mouseButtons = 0;
        _hasMousePosition = false;
        _frameWidth = 0;
        _frameHeight = 0;
        _bitmap = null;
        VideoImage.Source = null;
        PlaceholderText.IsVisible = true;
        try
        {
            if (_client is null)
                _cancellation?.Cancel();
            if (_client is not null)
            {
                _client.FrameReceived -= Client_FrameReceived;
                _client.StateChanged -= Client_StateChanged;
                await _client.DisposeAsync();
            }
            if (_runTask is not null)
                await _runTask;
        }
        catch (Exception error) when (error is not OperationCanceledException)
        {
            Debug.WriteLine($"KVM shutdown: {error.Message}");
        }
        _codec?.Dispose();
        _cancellation?.Dispose();
        _client = null;
        _codec = null;
        _cancellation = null;
        _runTask = null;
    }

    private void Client_StateChanged(object? sender, string message)
    {
        Dispatcher.UIThread.Post(() =>
        {
            if (_closing || (_frameWidth > 0 && message == "KVM control granted"))
                return;
            StatusText.Text = message;
        });
    }

    private void Client_FrameReceived(object? sender, NativeVideoFrame frame)
    {
        if (_closing)
            return;
        _pendingFrame = frame;
        if (Interlocked.Exchange(ref _renderScheduled, 1) == 0)
            Dispatcher.UIThread.Post(RenderPendingFrame, DispatcherPriority.Render);
    }

    private void RenderPendingFrame()
    {
        _renderScheduled = 0;
        try
        {
            var frame = Interlocked.Exchange(ref _pendingFrame, null);
            if (_closing || frame is null)
                return;
            var firstFrame = _frameWidth == 0;
            if (_bitmap is null || _frameWidth != frame.Width || _frameHeight != frame.Height)
            {
                _bitmap = new WriteableBitmap(new PixelSize(frame.Width, frame.Height), new Vector(96, 96), PixelFormat.Bgra8888, AlphaFormat.Opaque);
                _frameWidth = frame.Width;
                _frameHeight = frame.Height;
                StatusText.Text = $"Native IVTP · {frame.Width} × {frame.Height} · Click the display to use keyboard and mouse";
            }
            using (var target = _bitmap.Lock())
            {
                for (var row = 0; row < frame.Height; row++)
                    Marshal.Copy(frame.BgraPixels, row * frame.Width * 4, target.Address + row * target.RowBytes, frame.Width * 4);
            }
            VideoImage.Source = _bitmap;
            PlaceholderText.IsVisible = false;
            if (firstFrame)
                ConsoleArea.Focus();
        }
        catch (Exception error)
        {
            StatusText.Text = $"Native video rendering failed: {error.Message}";
            Debug.WriteLine($"[KVM render] {error}");
        }
    }

    private void ConsoleArea_GotFocus(object? sender, RoutedEventArgs e)
    {
        if (_frameWidth > 0)
            StatusText.Text = $"Native IVTP · {_frameWidth} × {_frameHeight} · Keyboard and mouse ready";
    }

    private async void ConsoleArea_KeyDown(object? sender, KeyEventArgs e)
    {
        var key = VirtualKeyMap.FromAvalonia(e.Key);
        if (_client is null || key == VirtualKey.None)
            return;
        _keysDown.Add(key);
        e.Handled = true;
        await SendKeySafeAsync(key, true);
    }

    private async void ConsoleArea_KeyUp(object? sender, KeyEventArgs e)
    {
        var key = VirtualKeyMap.FromAvalonia(e.Key);
        if (_client is null || key == VirtualKey.None)
            return;
        _keysDown.Remove(key);
        e.Handled = true;
        await SendKeySafeAsync(key, false);
    }

    private async void ConsoleArea_LostFocus(object? sender, RoutedEventArgs e)
    {
        foreach (var key in _keysDown)
            await SendKeySafeAsync(key, false);
        _keysDown.Clear();
        _mouseButtons = 0;
        if (_hasMousePosition)
            await SendMouseSafeAsync(_mouseX, _mouseY, 0);
    }

    private async Task SendKeySafeAsync(VirtualKey key, bool down)
    {
        if (_client is null || _closing)
            return;
        try
        {
            await _client.SendKeyAsync(key, down, _cancellation?.Token ?? default);
        }
        catch (OperationCanceledException)
        {
        }
        catch (Exception error)
        {
            Debug.WriteLine($"KVM keyboard input: {error.Message}");
        }
    }

    private void ConsoleArea_PointerPressed(object? sender, PointerPressedEventArgs e)
    {
        ConsoleArea.Focus();
        e.Pointer.Capture(ConsoleArea);
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: true);
        e.Handled = true;
    }

    private void ConsoleArea_PointerMoved(object? sender, PointerEventArgs e)
    {
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: false);
    }

    private void ConsoleArea_PointerReleased(object? sender, PointerReleasedEventArgs e)
    {
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: true);
        e.Pointer.Capture(null);
        e.Handled = true;
    }

    private void ConsoleArea_PointerCaptureLost(object? sender, PointerCaptureLostEventArgs e)
    {
        _mouseButtons = 0;
        if (_hasMousePosition)
            _ = SendMouseSafeAsync(_mouseX, _mouseY, 0);
    }

    private void ConsoleArea_PointerWheelChanged(object? sender, PointerWheelEventArgs e)
    {
        var wheel = (sbyte)Math.Clamp((int)e.Delta.Y, -127, 127);
        SendMouse(e, wheel, force: true);
        e.Handled = true;
    }

    private static byte MouseButtons(PointerPointProperties properties) =>
        (byte)((properties.IsLeftButtonPressed ? 1 : 0) |
               (properties.IsRightButtonPressed ? 2 : 0) |
               (properties.IsMiddleButtonPressed ? 4 : 0));

    private void SendMouse(PointerEventArgs e, sbyte wheel, bool force)
    {
        if (_client is null || _closing || _frameWidth <= 0 || _frameHeight <= 0)
            return;
        if (!force && _mouseClock.ElapsedMilliseconds < 33)
            return;
        if (VideoImage.Bounds.Width <= 0 || VideoImage.Bounds.Height <= 0)
            return;
        var scale = Math.Min(VideoImage.Bounds.Width / _frameWidth, VideoImage.Bounds.Height / _frameHeight);
        var width = _frameWidth * scale;
        var height = _frameHeight * scale;
        var offsetX = (VideoImage.Bounds.Width - width) / 2;
        var offsetY = (VideoImage.Bounds.Height - height) / 2;
        var point = e.GetCurrentPoint(VideoImage).Position;
        var x = Math.Clamp((point.X - offsetX) / width, 0, 1);
        var y = Math.Clamp((point.Y - offsetY) / height, 0, 1);
        _mouseX = (ushort)Math.Clamp(Math.Round(x * 32767), 0, 32767);
        _mouseY = (ushort)Math.Clamp(Math.Round(y * 32767), 0, 32767);
        _hasMousePosition = true;
        _mouseClock.Restart();
        _ = SendMouseSafeAsync(_mouseX, _mouseY, wheel);
    }

    private async Task SendMouseSafeAsync(ushort x, ushort y, sbyte wheel)
    {
        if (_client is null || _closing)
            return;
        await _mouseLock.WaitAsync();
        try
        {
            if (_client is not null && !_closing)
                await _client.SendMouseAsync(_mouseButtons, x, y, wheel, _cancellation?.Token ?? default);
        }
        catch (OperationCanceledException)
        {
        }
        catch (Exception error)
        {
            Debug.WriteLine($"KVM mouse input: {error.Message}");
        }
        finally
        {
            _mouseLock.Release();
        }
    }
}
