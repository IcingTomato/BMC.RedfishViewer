using System.Diagnostics;
using System.Runtime.InteropServices.WindowsRuntime;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.UI.Xaml.Media.Imaging;
using NVL72_RedfishViewer.Services.Kvm;
using Windows.System;
using Microsoft.UI.Input;

namespace NVL72_RedfishViewer;

public sealed partial class KvmPage : Page
{
    private NativeKvmClient? _client;
    private NativeKvmCodec? _codec;
    private CancellationTokenSource? _cancellation;
    private Task? _runTask;
    private WriteableBitmap? _bitmap;
    private bool _loaded;
    private bool _closing;
    private bool _mouseSending;
    private int _frameWidth;
    private int _frameHeight;
    private byte _mouseButtons;
    private readonly HashSet<VirtualKey> _keysDown = [];
    private readonly Stopwatch _mouseClock = Stopwatch.StartNew();

    public KvmPage() => InitializeComponent();

    private async void KvmPage_Loaded(object sender, RoutedEventArgs e)
    {
        if (_loaded)
            return;
        _loaded = true;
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

    private void Client_StateChanged(object? sender, string message)
    {
        DispatcherQueue.TryEnqueue(() =>
        {
            if (!_closing)
                StatusText.Text = message;
        });
    }

    private void Client_FrameReceived(object? sender, NativeVideoFrame frame)
    {
        DispatcherQueue.TryEnqueue(() =>
        {
            if (_closing)
                return;
            if (_bitmap is null || _frameWidth != frame.Width || _frameHeight != frame.Height)
            {
                _bitmap = new WriteableBitmap(frame.Width, frame.Height);
                VideoImage.Source = _bitmap;
                _frameWidth = frame.Width;
                _frameHeight = frame.Height;
                StatusText.Text = $"Native IVTP · {frame.Width} × {frame.Height} · Click the display to use keyboard and mouse";
            }
            using var stream = _bitmap.PixelBuffer.AsStream();
            stream.Write(frame.BgraPixels, 0, frame.BgraPixels.Length);
            _bitmap.Invalidate();
            PlaceholderText.Visibility = Visibility.Collapsed;
            ConsoleArea.Focus(FocusState.Programmatic);
        });
    }

    private async void ReconnectButton_Click(object sender, RoutedEventArgs e)
    {
        await StopClientAsync();
        Frame.Navigate(typeof(KvmPage));
    }

    private void ConsoleArea_GotFocus(object sender, RoutedEventArgs e)
    {
        if (_frameWidth > 0)
            StatusText.Text = $"Native IVTP · {_frameWidth} × {_frameHeight} · Keyboard and mouse ready";
    }

    private async void ConsoleArea_KeyDown(object sender, KeyRoutedEventArgs e)
    {
        if (_client is null)
            return;
        _keysDown.Add(e.Key);
        e.Handled = true;
        await SendKeySafeAsync(e.Key, true);
    }

    private async void ConsoleArea_KeyUp(object sender, KeyRoutedEventArgs e)
    {
        if (_client is null)
            return;
        _keysDown.Remove(e.Key);
        e.Handled = true;
        await SendKeySafeAsync(e.Key, false);
    }

    private async void ConsoleArea_LostFocus(object sender, RoutedEventArgs e)
    {
        foreach (var key in _keysDown)
            await SendKeySafeAsync(key, false);
        _keysDown.Clear();
        _mouseButtons = 0;
    }

    private async Task SendKeySafeAsync(VirtualKey key, bool down)
    {
        if (_client is null || _closing)
            return;
        try
        {
            await _client.SendKeyAsync(key, down, _cancellation?.Token ?? default);
        }
        catch (Exception error) when (error is not OperationCanceledException)
        {
            Debug.WriteLine($"KVM keyboard input: {error.Message}");
        }
    }

    private void ConsoleArea_PointerPressed(object sender, PointerRoutedEventArgs e)
    {
        if (!ConsoleArea.Focus(FocusState.Pointer))
            ConsoleArea.Focus(FocusState.Programmatic);
        ConsoleArea.CapturePointer(e.Pointer);
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: true);
    }

    private void ConsoleArea_PointerMoved(object sender, PointerRoutedEventArgs e)
    {
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: false);
    }

    private void ConsoleArea_PointerReleased(object sender, PointerRoutedEventArgs e)
    {
        _mouseButtons = MouseButtons(e.GetCurrentPoint(VideoImage).Properties);
        SendMouse(e, 0, force: true);
        ConsoleArea.ReleasePointerCapture(e.Pointer);
    }

    private void ConsoleArea_PointerCaptureLost(object sender, PointerRoutedEventArgs e)
    {
        _mouseButtons = 0;
        SendMouse(e, 0, force: true);
    }

    private void ConsoleArea_PointerWheelChanged(object sender, PointerRoutedEventArgs e)
    {
        var wheel = (sbyte)Math.Clamp(e.GetCurrentPoint(VideoImage).Properties.MouseWheelDelta / 120, -127, 127);
        SendMouse(e, wheel, force: true);
        e.Handled = true;
    }

    private static byte MouseButtons(PointerPointProperties properties) =>
        (byte)((properties.IsLeftButtonPressed ? 1 : 0) |
               (properties.IsRightButtonPressed ? 2 : 0) |
               (properties.IsMiddleButtonPressed ? 4 : 0));

    private void SendMouse(PointerRoutedEventArgs e, sbyte wheel, bool force)
    {
        if (_client is null || _mouseSending || _frameWidth <= 0 || _frameHeight <= 0)
            return;
        if (!force && _mouseClock.ElapsedMilliseconds < 33)
            return;
        if (VideoImage.ActualWidth <= 0 || VideoImage.ActualHeight <= 0)
            return;
        var scale = Math.Min(VideoImage.ActualWidth / _frameWidth, VideoImage.ActualHeight / _frameHeight);
        var width = _frameWidth * scale;
        var height = _frameHeight * scale;
        var offsetX = (VideoImage.ActualWidth - width) / 2;
        var offsetY = (VideoImage.ActualHeight - height) / 2;
        var point = e.GetCurrentPoint(VideoImage).Position;
        var x = Math.Clamp((point.X - offsetX) / width, 0, 1);
        var y = Math.Clamp((point.Y - offsetY) / height, 0, 1);
        var nativeX = (ushort)Math.Clamp(Math.Round(x * 32767), 0, 32767);
        var nativeY = (ushort)Math.Clamp(Math.Round(y * 32767), 0, 32767);
        _mouseClock.Restart();
        _ = SendMouseSafeAsync(nativeX, nativeY, wheel);
    }

    private async Task SendMouseSafeAsync(ushort x, ushort y, sbyte wheel)
    {
        if (_client is null || _closing || _mouseSending)
            return;
        _mouseSending = true;
        try
        {
            await _client.SendMouseAsync(_mouseButtons, x, y, wheel, _cancellation?.Token ?? default);
        }
        catch (Exception error) when (error is not OperationCanceledException)
        {
            Debug.WriteLine($"KVM mouse input: {error.Message}");
        }
        finally
        {
            _mouseSending = false;
        }
    }

    private async void KvmPage_Unloaded(object sender, RoutedEventArgs e) => await StopClientAsync();

    private async Task StopClientAsync()
    {
        _closing = true;
        try
        {
            _cancellation?.Cancel();
            if (_client is not null)
                await _client.DisposeAsync();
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
        _runTask = null;
    }
}
