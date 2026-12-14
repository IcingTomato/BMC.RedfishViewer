using System.Buffers.Binary;
using System.Diagnostics;

namespace NVL72_RedfishViewer.Services.Kvm;

public sealed record NativeVideoFrame(int Width, int Height, byte[] BgraPixels);

public sealed class NativeKvmCodec : IDisposable
{
    private readonly Process _process;
    private readonly SemaphoreSlim _ioLock = new(1, 1);
    private bool _disposed;

    public NativeKvmCodec()
    {
        var executable = Path.Combine(AppContext.BaseDirectory, "Native", "KvmCodec.exe");
        if (!File.Exists(executable))
            throw new FileNotFoundException("Native KVM decoder was not found", executable);
        _process = new Process
        {
            StartInfo = new ProcessStartInfo
            {
                FileName = executable,
                UseShellExecute = false,
                CreateNoWindow = true,
                RedirectStandardInput = true,
                RedirectStandardOutput = true,
                RedirectStandardError = true
            },
            EnableRaisingEvents = true
        };
        if (!_process.Start())
            throw new InvalidOperationException("Unable to start the native KVM decoder");
        _process.ErrorDataReceived += (_, args) =>
        {
            if (!string.IsNullOrWhiteSpace(args.Data))
                Debug.WriteLine($"KVM codec: {args.Data}");
        };
        _process.BeginErrorReadLine();
    }

    public async Task<NativeVideoFrame> DecodeAsync(ReadOnlyMemory<byte> encoded, CancellationToken cancellationToken)
    {
        ObjectDisposedException.ThrowIf(_disposed, this);
        await _ioLock.WaitAsync(cancellationToken);
        try
        {
            if (_process.HasExited)
                throw new InvalidOperationException("Native KVM decoder exited");
            var input = _process.StandardInput;
            var size = BitConverter.GetBytes(encoded.Length);
            await input.BaseStream.WriteAsync(size, cancellationToken);
            await input.BaseStream.WriteAsync(encoded, cancellationToken);
            await input.BaseStream.FlushAsync(cancellationToken);

            var output = _process.StandardOutput.BaseStream;
            var header = await ReadExactAsync(output, 16, cancellationToken);
            var width = BinaryPrimitives.ReadInt32LittleEndian(header.AsSpan(0, 4));
            var height = BinaryPrimitives.ReadInt32LittleEndian(header.AsSpan(4, 4));
            var pixelBytes = BinaryPrimitives.ReadInt32LittleEndian(header.AsSpan(8, 4));
            var errorBytes = BinaryPrimitives.ReadInt32LittleEndian(header.AsSpan(12, 4));
            if (width < 0 || height < 0 || width > 4096 || height > 4096 ||
                pixelBytes < 0 || pixelBytes != width * height * 4 || errorBytes < 0 || errorBytes > 1024 * 1024)
                throw new InvalidDataException("Native KVM decoder returned an invalid frame header");
            var pixels = await ReadExactAsync(output, pixelBytes, cancellationToken);
            var error = System.Text.Encoding.UTF8.GetString(await ReadExactAsync(output, errorBytes, cancellationToken));
            if (error.Length > 0)
                throw new InvalidDataException(error);
            return new NativeVideoFrame(width, height, pixels);
        }
        finally
        {
            _ioLock.Release();
        }
    }

    private static async Task<byte[]> ReadExactAsync(Stream stream, int count, CancellationToken cancellationToken)
    {
        var buffer = new byte[count];
        var offset = 0;
        while (offset < count)
        {
            var read = await stream.ReadAsync(buffer.AsMemory(offset), cancellationToken);
            if (read == 0)
                throw new EndOfStreamException();
            offset += read;
        }
        return buffer;
    }

    public void Dispose()
    {
        if (_disposed)
            return;
        _disposed = true;
        try
        {
            _process.StandardInput.Close();
            if (!_process.WaitForExit(500))
                _process.Kill(entireProcessTree: true);
        }
        catch (InvalidOperationException)
        {
        }
        _process.Dispose();
        _ioLock.Dispose();
    }
}
