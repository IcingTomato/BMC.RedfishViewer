using System.Buffers.Binary;
using Windows.System;

namespace NVL72_RedfishViewer.Services.Kvm;

public sealed class NativeKvmInput
{
    private readonly HashSet<VirtualKey> _pressed = [];
    private byte _modifiers;

    public void Reset()
    {
        _pressed.Clear();
        _modifiers = 0;
    }

    public byte[] SetKey(VirtualKey key, bool down)
    {
        var modifier = ModifierFor(key);
        if (modifier != 0)
        {
            if (down)
                _modifiers |= modifier;
            else
                _modifiers = (byte)(_modifiers & ~modifier);
        }
        else if (UsageFor(key) != 0)
        {
            if (down)
                _pressed.Add(key);
            else
                _pressed.Remove(key);
        }

        var report = new byte[8];
        report[0] = _modifiers;
        var index = 2;
        foreach (var pressed in _pressed.Take(6))
            report[index++] = UsageFor(pressed);
        return report;
    }

    public byte[] BuildKeyboardReport(byte[] usb, uint sequence) =>
        BuildIusb(9, 48, 16, 0, usb, sequence);

    public byte[] BuildMouseReport(byte buttons, ushort x, ushort y, sbyte wheel, uint sequence)
    {
        x = Math.Min(x, (ushort)0x7FFF);
        y = Math.Min(y, (ushort)0x7FFF);
        var usb = new byte[6];
        usb[0] = buttons;
        BinaryPrimitives.WriteUInt16LittleEndian(usb.AsSpan(1), x);
        BinaryPrimitives.WriteUInt16LittleEndian(usb.AsSpan(3), y);
        usb[5] = unchecked((byte)wheel);
        return BuildIusb(7, 49, 32, 1, usb, sequence);
    }

    private static byte[] BuildIusb(uint reportField, byte device, byte protocol, byte interfaceNumber, byte[] usb, uint sequence)
    {
        var packet = new byte[41 + usb.Length];
        BinaryPrimitives.WriteUInt16LittleEndian(packet, 1);
        BinaryPrimitives.WriteUInt32LittleEndian(packet.AsSpan(2), (uint)(packet.Length - 8));
        BinaryPrimitives.WriteUInt16LittleEndian(packet.AsSpan(6), 0);
        "IUSB    "u8.CopyTo(packet.AsSpan(8));
        packet[16] = 1;
        packet[17] = 0;
        packet[18] = 32;
        BinaryPrimitives.WriteUInt32LittleEndian(packet.AsSpan(20), reportField);
        packet[24] = 0;
        packet[25] = device;
        packet[26] = protocol;
        packet[27] = 0x80;
        packet[28] = 2;
        packet[29] = interfaceNumber;
        BinaryPrimitives.WriteUInt32LittleEndian(packet.AsSpan(32), sequence);
        packet[40] = (byte)usb.Length;
        usb.CopyTo(packet, 41);
        var sum = 0;
        for (var index = 8; index < 40; index++)
            sum = (sum + packet[index]) & 0xFF;
        packet[19] = unchecked((byte)-sum);
        return packet;
    }

    private static byte ModifierFor(VirtualKey key) => key switch
    {
        VirtualKey.Control or VirtualKey.LeftControl => 0x01,
        VirtualKey.Shift or VirtualKey.LeftShift => 0x02,
        VirtualKey.Menu or VirtualKey.LeftMenu => 0x04,
        VirtualKey.LeftWindows => 0x08,
        VirtualKey.RightControl => 0x10,
        VirtualKey.RightShift => 0x20,
        VirtualKey.RightMenu => 0x40,
        VirtualKey.RightWindows => 0x80,
        _ => 0
    };

    private static byte UsageFor(VirtualKey key)
    {
        if (key is >= VirtualKey.A and <= VirtualKey.Z)
            return (byte)(0x04 + key - VirtualKey.A);
        if (key is >= VirtualKey.Number1 and <= VirtualKey.Number9)
            return (byte)(0x1E + key - VirtualKey.Number1);
        if (key is >= VirtualKey.F1 and <= VirtualKey.F12)
            return (byte)(0x3A + key - VirtualKey.F1);
        if (key is >= VirtualKey.NumberPad1 and <= VirtualKey.NumberPad9)
            return (byte)(0x59 + key - VirtualKey.NumberPad1);
        return key switch
        {
            VirtualKey.Number0 => 0x27,
            VirtualKey.Enter => 0x28,
            VirtualKey.Escape => 0x29,
            VirtualKey.Back => 0x2A,
            VirtualKey.Tab => 0x2B,
            VirtualKey.Space => 0x2C,
            (VirtualKey)0xBD => 0x2D,
            (VirtualKey)0xBB => 0x2E,
            (VirtualKey)0xDB => 0x2F,
            (VirtualKey)0xDD => 0x30,
            (VirtualKey)0xDC => 0x31,
            (VirtualKey)0xBA => 0x33,
            (VirtualKey)0xDE => 0x34,
            (VirtualKey)0xC0 => 0x35,
            (VirtualKey)0xBC => 0x36,
            (VirtualKey)0xBE => 0x37,
            (VirtualKey)0xBF => 0x38,
            VirtualKey.CapitalLock => 0x39,
            (VirtualKey)0x2C => 0x46,
            VirtualKey.Scroll => 0x47,
            VirtualKey.Pause => 0x48,
            VirtualKey.Insert => 0x49,
            VirtualKey.Home => 0x4A,
            VirtualKey.PageUp => 0x4B,
            VirtualKey.Delete => 0x4C,
            VirtualKey.End => 0x4D,
            VirtualKey.PageDown => 0x4E,
            VirtualKey.Right => 0x4F,
            VirtualKey.Left => 0x50,
            VirtualKey.Down => 0x51,
            VirtualKey.Up => 0x52,
            (VirtualKey)0x90 => 0x53,
            VirtualKey.Divide => 0x54,
            VirtualKey.Multiply => 0x55,
            VirtualKey.Subtract => 0x56,
            VirtualKey.Add => 0x57,
            VirtualKey.NumberPad0 => 0x62,
            VirtualKey.Decimal => 0x63,
            VirtualKey.Application => 0x65,
            _ => 0
        };
    }
}
