using System.ComponentModel;
using System.Runtime.CompilerServices;
using Avalonia.Controls;
using Avalonia.Interactivity;

namespace BMC.RedfishViewer.Mac.Pages;

public partial class ConfirmDialog : Window, INotifyPropertyChanged
{
    private string _message = "";
    private string _target = "";
    private string _primaryText = "Confirm";
    private bool _showCancel = true;

    public ConfirmDialog()
    {
        InitializeComponent();
        DataContext = this;
    }

    private PropertyChangedEventHandler? _propertyChanged;

    event PropertyChangedEventHandler? INotifyPropertyChanged.PropertyChanged
    {
        add => _propertyChanged += value;
        remove => _propertyChanged -= value;
    }

    public string Message
    {
        get => _message;
        set => SetField(ref _message, value);
    }

    public string Target
    {
        get => _target;
        set => SetField(ref _target, value);
    }

    public string PrimaryText
    {
        get => _primaryText;
        set => SetField(ref _primaryText, value);
    }

    public bool ShowCancel
    {
        get => _showCancel;
        set => SetField(ref _showCancel, value);
    }

    public bool Confirmed { get; private set; }

    private void SetField<T>(ref T field, T value, [CallerMemberName] string? name = null)
    {
        if (EqualityComparer<T>.Default.Equals(field, value))
            return;
        field = value;
        _propertyChanged?.Invoke(this, new PropertyChangedEventArgs(name));
    }

    private void Primary_Click(object? sender, RoutedEventArgs e)
    {
        Confirmed = true;
        Close();
    }

    private void Cancel_Click(object? sender, RoutedEventArgs e) => Close();
}
