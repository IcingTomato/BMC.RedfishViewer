using System.Text.Json;
using Microsoft.UI.Xaml;
using Microsoft.UI.Xaml.Controls;
using Microsoft.UI.Xaml.Input;
using Microsoft.Web.WebView2.Core;
using NVL72_RedfishViewer.Services;

namespace NVL72_RedfishViewer;

public sealed partial class KvmPage : Page
{
    private RedfishClient? _client;
    private bool _loaded;
    private bool _closing;
    private bool _loginAttempted;
    private bool _workflowRunning;
    private bool _launchRequested;
    private bool _consoleRequested;
    private string? _profileDirectory;

    public KvmPage() => InitializeComponent();

    private async void KvmPage_Loaded(object sender, RoutedEventArgs e)
    {
        if (_loaded)
            return;
        _loaded = true;
        _client = App.Session.SelectedHost?.Client;
        if (_client is null)
        {
            StatusText.Text = "请先在“连接与主机”页面连接 BMC";
            return;
        }

        try
        {
            _profileDirectory = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
                "NVL72.RedfishViewer", "KvmProfiles", Guid.NewGuid().ToString("N"));
            Directory.CreateDirectory(_profileDirectory);
            var environment = await CoreWebView2Environment.CreateWithOptionsAsync(
                null, _profileDirectory, new CoreWebView2EnvironmentOptions());
            await SessionView.EnsureCoreWebView2Async(environment);
            await KvmView.EnsureCoreWebView2Async(environment);
            ConfigureBrowser(SessionView);
            ConfigureBrowser(KvmView);
            SessionView.CoreWebView2.NewWindowRequested += SessionView_NewWindowRequested;
            SessionView.CoreWebView2.NavigationCompleted += SessionView_NavigationCompleted;
            KvmView.CoreWebView2.NavigationCompleted += KvmView_NavigationCompleted;
            StatusText.Text = "正在登录 BMC 网页控制台…";
            SessionView.Source = _client.BaseUri;
        }
        catch (Exception error)
        {
            StatusText.Text = $"KVM 初始化失败：{error.Message}";
        }
    }

    private void ConfigureBrowser(WebView2 view)
    {
        var browser = view.CoreWebView2;
        browser.BasicAuthenticationRequested += (_, args) =>
        {
            if (_client is not null && IsBmcUri(args.Uri))
            {
                args.Response.UserName = _client.Settings.UserName;
                args.Response.Password = _client.Settings.Password;
            }
        };
        browser.ServerCertificateErrorDetected += (_, args) =>
        {
            args.Action = _client?.Settings.Insecure == true && IsBmcUri(args.RequestUri)
                ? CoreWebView2ServerCertificateErrorAction.AlwaysAllow
                : CoreWebView2ServerCertificateErrorAction.Default;
        };
        browser.NavigationStarting += (_, args) =>
        {
            if (!IsBmcUri(args.Uri))
            {
                args.Cancel = true;
                StatusText.Text = "已阻止 KVM 页面跳转到其他主机";
            }
        };
    }

    private bool IsBmcUri(string address) =>
        _client is not null &&
        Uri.TryCreate(address, UriKind.Absolute, out var uri) &&
        Uri.Compare(uri, _client.BaseUri, UriComponents.SchemeAndServer, UriFormat.Unescaped,
            StringComparison.OrdinalIgnoreCase) == 0;

    private async void SessionView_NavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs args)
    {
        if (!args.IsSuccess)
        {
            StatusText.Text = $"BMC 网页加载失败：{args.WebErrorStatus}";
            return;
        }
        await RunLoginWorkflowAsync();
    }

    private async Task RunLoginWorkflowAsync()
    {
        if (_workflowRunning || _consoleRequested || _closing || _client is null)
            return;
        _workflowRunning = true;
        try
        {
            for (var attempt = 0; attempt < 90 && !_consoleRequested && !_closing; attempt++)
            {
                var result = await SessionView.CoreWebView2.ExecuteScriptAsync("""
                    (() => {
                        const login = document.getElementById('login_form');
                        const launch = document.getElementById('download');
                        const error = document.querySelector('.alert-danger:not(.hide)');
                        return {
                            login: Boolean(login && !login.classList.contains('hide') && document.getElementById('userid')),
                            authenticated: Boolean(document.querySelector('.user-menu')) || (location.hash.length > 1 && location.hash !== '#login'),
                            hash: location.hash,
                            launch: Boolean(launch),
                            disabled: launch ? launch.disabled : true,
                            error: error ? error.innerText.trim().slice(0, 300) : ''
                        };
                    })()
                    """);
                using var state = JsonDocument.Parse(result);
                var root = state.RootElement;
                var login = root.GetProperty("login").GetBoolean();
                var launch = root.GetProperty("launch").GetBoolean();
                var hash = root.GetProperty("hash").GetString() ?? "";
                var error = root.GetProperty("error").GetString() ?? "";

                if (login)
                {
                    if (!_loginAttempted)
                    {
                        _loginAttempted = true;
                        var username = JsonSerializer.Serialize(_client.Settings.UserName);
                        var password = JsonSerializer.Serialize(_client.Settings.Password);
                        await SessionView.CoreWebView2.ExecuteScriptAsync($$"""
                            (() => {
                                const setValue = (element, value) => {
                                    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set;
                                    setter.call(element, value);
                                    element.dispatchEvent(new Event('input', { bubbles: true }));
                                    element.dispatchEvent(new Event('change', { bubbles: true }));
                                };
                                setValue(document.getElementById('userid'), {{username}});
                                setValue(document.getElementById('password'), {{password}});
                                document.getElementById('btn-login').click();
                            })()
                            """);
                        StatusText.Text = "正在使用当前 BMC 凭据登录…";
                    }
                    else if (attempt >= 20 && error.Length > 0)
                    {
                        StatusText.Text = $"BMC 网页登录未成功：{error}";
                        return;
                    }
                }
                else if (!root.GetProperty("authenticated").GetBoolean())
                {
                    StatusText.Text = _loginAttempted ? "正在等待 BMC 建立网页会话…" : "正在等待 BMC 登录页面就绪…";
                }
                else if (!string.Equals(hash, "#remote_control", StringComparison.OrdinalIgnoreCase))
                {
                    await SessionView.CoreWebView2.ExecuteScriptAsync("location.hash = 'remote_control';");
                    StatusText.Text = "正在打开 BMC 远程控制台…";
                }
                else if (launch && !_launchRequested)
                {
                    if (!root.GetProperty("disabled").GetBoolean())
                    {
                        _launchRequested = true;
                        await SessionView.CoreWebView2.ExecuteScriptAsync("document.getElementById('download').click();");
                        StatusText.Text = "正在启动 HTML5 KVM 视频与键鼠会话…";
                    }
                }
                else if (launch && _launchRequested && attempt >= 30 && error.Length > 0)
                {
                    StatusText.Text = $"KVM 未能启动：{error}";
                    return;
                }

                await Task.Delay(500);
            }
            if (!_consoleRequested && !_closing)
                StatusText.Text = "自动打开 KVM 超时，请重新连接，或在页面中手动登录并启动 KVM";
        }
        catch (Exception error) when (error is InvalidOperationException or JsonException or ArgumentException)
        {
            if (!_closing)
                StatusText.Text = $"KVM 页面准备失败：{error.Message}";
        }
        finally
        {
            _workflowRunning = false;
        }
    }

    private void SessionView_NewWindowRequested(object sender, CoreWebView2NewWindowRequestedEventArgs args)
    {
        args.Handled = true;
        if (_closing || _consoleRequested || !Uri.TryCreate(args.Uri, UriKind.Absolute, out var uri) ||
            !IsBmcUri(args.Uri) || !string.Equals(uri.AbsolutePath, "/viewer.html", StringComparison.OrdinalIgnoreCase))
            return;

        _consoleRequested = true;
        args.NewWindow = KvmView.CoreWebView2;
        SessionView.Visibility = Visibility.Collapsed;
        KvmView.Visibility = Visibility.Visible;
        StatusText.Text = "KVM 控制台已打开，正在连接视频与键鼠会话…";
        KvmView.Focus(FocusState.Programmatic);
    }

    private async void KvmView_NavigationCompleted(object sender, CoreWebView2NavigationCompletedEventArgs args)
    {
        if (!args.IsSuccess)
        {
            StatusText.Text = $"KVM 控制台加载失败：{args.WebErrorStatus}";
            return;
        }

        try
        {
            for (var attempt = 0; attempt < 40 && !_closing; attempt++)
            {
                var result = await KvmView.CoreWebView2.ExecuteScriptAsync(
                    "Boolean(window._video && window._video.running)");
                if (result == "true")
                {
                    await KvmView.CoreWebView2.ExecuteScriptAsync("document.getElementById('kvm_textbox')?.focus();");
                    KvmView.Focus(FocusState.Programmatic);
                    StatusText.Text = "KVM 已连接。点击画面后，可用键盘鼠标控制操作系统；组合键请使用控制台菜单发送";
                    return;
                }
                await Task.Delay(500);
            }
            if (!_closing)
                StatusText.Text = "控制台已打开。若未显示画面，请使用控制台中的 Start KVM，或点击“重新连接”";
        }
        catch (InvalidOperationException) when (_closing)
        {
        }
    }

    private void ReconnectButton_Click(object sender, RoutedEventArgs e) => Frame.Navigate(typeof(KvmPage));

    private async void KvmPage_Unloaded(object sender, RoutedEventArgs e)
    {
        _closing = true;
        SessionView.Close();
        KvmView.Close();
        if (_profileDirectory is null)
            return;
        for (var attempt = 0; attempt < 8; attempt++)
        {
            try
            {
                Directory.Delete(_profileDirectory, recursive: true);
                return;
            }
            catch (IOException) when (attempt < 7)
            {
                await Task.Delay(250);
            }
            catch (UnauthorizedAccessException)
            {
                return;
            }
        }
    }
}
