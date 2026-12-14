using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;

namespace NVL72_RedfishViewer.ViewModels;

public abstract partial class PageViewModelBase : ObservableObject
{
    private CancellationTokenSource? _operationSource;

    [ObservableProperty]
    public partial bool IsBusy { get; set; }

    [ObservableProperty]
    public partial string StatusMessage { get; set; } = "";

    [ObservableProperty]
    public partial string ErrorMessage { get; set; } = "";

    [ObservableProperty]
    public partial string ProgressMessage { get; set; } = "";

    [RelayCommand]
    public void Cancel() => _operationSource?.Cancel();

    protected async Task RunOperationAsync(Func<CancellationToken, Task> operation, string busyMessage)
    {
        if (IsBusy)
            return;
        IsBusy = true;
        ErrorMessage = "";
        StatusMessage = busyMessage;
        ProgressMessage = "";
        _operationSource = new CancellationTokenSource();
        try
        {
            await operation(_operationSource.Token);
        }
        catch (OperationCanceledException)
        {
            StatusMessage = "Operation canceled";
        }
        catch (Exception error)
        {
            ErrorMessage = error is Models.RedfishError redfishError ? redfishError.ToString() : error.Message;
            StatusMessage = "Operation failed";
        }
        finally
        {
            _operationSource.Dispose();
            _operationSource = null;
            ProgressMessage = "";
            IsBusy = false;
        }
    }

    protected static string SafeFileHost(string host) => string.Join("_", host.Split(Path.GetInvalidFileNameChars())).Replace(':', '_');
}
