using Avalonia.Input;
using Windows.System;

namespace BMC.RedfishViewer.Mac.Kvm;

public static class VirtualKeyMap
{
    public static VirtualKey FromAvalonia(Key key)
    {
        if (key >= Key.D0 && key <= Key.D9)
            return (VirtualKey)((int)VirtualKey.Number0 + key - Key.D0);
        if (key >= Key.A && key <= Key.Z)
            return (VirtualKey)((int)VirtualKey.A + key - Key.A);
        if (key >= Key.F1 && key <= Key.F12)
            return (VirtualKey)((int)VirtualKey.F1 + key - Key.F1);
        if (key >= Key.NumPad1 && key <= Key.NumPad9)
            return (VirtualKey)((int)VirtualKey.NumberPad1 + key - Key.NumPad1);
        return key switch
        {
            Key.Back => VirtualKey.Back,
            Key.Tab => VirtualKey.Tab,
            Key.Enter => VirtualKey.Enter,
            Key.Pause => VirtualKey.Pause,
            Key.CapsLock => VirtualKey.CapitalLock,
            Key.Escape => VirtualKey.Escape,
            Key.Space => VirtualKey.Space,
            Key.PageUp => VirtualKey.PageUp,
            Key.PageDown => VirtualKey.PageDown,
            Key.End => VirtualKey.End,
            Key.Home => VirtualKey.Home,
            Key.Left => VirtualKey.Left,
            Key.Up => VirtualKey.Up,
            Key.Right => VirtualKey.Right,
            Key.Down => VirtualKey.Down,
            Key.Snapshot => VirtualKey.PrintScreen,
            Key.Insert => VirtualKey.Insert,
            Key.Delete => VirtualKey.Delete,
            Key.LWin => VirtualKey.LeftWindows,
            Key.RWin => VirtualKey.RightWindows,
            Key.Apps => VirtualKey.Application,
            Key.NumPad0 => VirtualKey.NumberPad0,
            Key.Multiply => VirtualKey.Multiply,
            Key.Add => VirtualKey.Add,
            Key.Subtract => VirtualKey.Subtract,
            Key.Decimal => VirtualKey.Decimal,
            Key.Divide => VirtualKey.Divide,
            Key.NumLock => VirtualKey.NumLock,
            Key.Scroll => VirtualKey.Scroll,
            Key.LeftShift => VirtualKey.LeftShift,
            Key.RightShift => VirtualKey.RightShift,
            Key.LeftCtrl => VirtualKey.LeftControl,
            Key.RightCtrl => VirtualKey.RightControl,
            Key.LeftAlt => VirtualKey.LeftMenu,
            Key.RightAlt => VirtualKey.RightMenu,
            Key.OemSemicolon => (VirtualKey)0xBA,
            Key.OemPlus => (VirtualKey)0xBB,
            Key.OemComma => (VirtualKey)0xBC,
            Key.OemMinus => (VirtualKey)0xBD,
            Key.OemPeriod => (VirtualKey)0xBE,
            Key.OemQuestion => (VirtualKey)0xBF,
            Key.OemTilde => (VirtualKey)0xC0,
            Key.OemOpenBrackets => (VirtualKey)0xDB,
            Key.OemPipe => (VirtualKey)0xDC,
            Key.OemCloseBrackets => (VirtualKey)0xDD,
            Key.OemQuotes => (VirtualKey)0xDE,
            _ => VirtualKey.None
        };
    }
}
