# BMC Redfish Viewer

一个面向通用 BMC 管理场景的 Redfish 查看器，支持 NVL72 / GB200 / GB300。Windows 同时提供 WinUI 3 与 Avalonia 版本，macOS 和 Linux 使用 Avalonia；支持多 BMC 查询、日志分析、GPU 显存指标和完整资源浏览。

- **下载即用：** [Windows Avalonia v1.4.2](https://github.com/IcingTomato/BMC.RedfishViewer/releases/tag/v1.4.2) · [WinUI / macOS / Linux v1.3.0](https://github.com/IcingTomato/BMC.RedfishViewer/releases/tag/v1.3.0)
- **作者：** [Github@IcingTomato](https://github.com/IcingTomato) · [icing.fun](https://icing.fun)
- **许可证：** [MIT License](LICENSE)

## 主要功能

- **多 BMC 连接**：支持单个主机、地址列表、IPv4/IPv6 范围、CIDR 和凭据文件。
- **整机摘要**：查看 Service Root、Systems、Chassis、Managers、型号、序列号、电源和健康状态。
- **日志中心**：查询 IPMI SEL、HGX 和其他日志服务，支持时间范围、级别、数量和文本筛选。
- **部件信息**：浏览 CPU、GPU、内存、存储、网络、PCIe、BIOS、风扇、电源、传感器、固件、账号、证书、事件和任务。
- **GPU 显存**：单独识别 GPU DRAM，读取并展示 `MemoryMetrics`，不与系统内存混淆。
- **远程 KVM（Windows）**：不加载 BMC 网页，直接通过 IVTP 接收 ASPEED 视频，支持 1080p/4K 和断线自动重试，可通过 USB HID 控制操作系统。
- **电源与 BMC 控制**：开机、正常关机、强制断电、强制重启和电源循环，也可独立重启 BMC 管理控制器，均需二次确认。
- **资源浏览器**：逐层查看 Redfish 动态 JSON、集合成员、分页、链接和原始 JSON。
- **导出**：导出 UTF-8 文本和原始 JSON。
- **ClearLog**：在资源明确声明 `LogService.ClearLog` 时，可通过确认对话框清除对应日志。
- **Material Design 图标**：界面使用扁平图标，密码框支持显示/隐藏。

## 界面截图

### 连接与主机

支持 HTTPS、自签名证书、自定义 CA、并发连接、逐机错误显示，以及密码显示/隐藏。

![连接与主机](docs/images/connection.png)

### 原生 KVM

不依赖 BMC 网页或 WebView2，使用原生 IVTP 视频和 USB HID 键鼠，支持分辨率变化与断线重连。

![原生 KVM](docs/images/kvm-native.png)

### 日志中心

筛选区域可以展开或收起，HGX 使用固定日志来源，避免扫描其他日志服务。

![日志中心](docs/images/logs.png)

### ClearLog Action

ClearLog 功能只执行资源明确声明的 `LogService.ClearLog`。电源控制是独立功能，详见下文。

![ClearLog Action](docs/images/clear-log.png)

## 下载与运行

### 系统要求

- Windows 10 1809（build 17763）或更高版本，x64。
- 无需安装 Python、.NET Runtime、Visual Studio 或 Windows App SDK。
- 运行程序不需要 Go、Python、浏览器或 WebView2 Runtime；单文件已包含原生视频解码器。
- 下载 Release 中的 `BMC.RedfishViewer.exe`，直接运行即可。

### 连接 BMC

1. 输入 BMC 地址、用户名和密码。
2. 默认使用 `https:443`。
3. 如果 BMC 使用自签名证书，可在受信管理网络中启用“允许自签名证书”，或选择自定义 CA。
4. 点击“连接 BMC”，然后在顶部下拉框切换当前主机。

凭据文件每行格式如下，支持空格、Tab 或 CSV：

```text
IP地址 用户名 密码
```

登录密码仅用于当前进程，不写入应用设置。原始 JSON 可能包含 BMC 返回的敏感信息，请按内部安全要求保管界面内容和导出文件。

## HGX 日志

HGX 模式仅读取以下集合及其成员，不扫描其他日志服务：

```text
/redfish/v1/Systems/HGX_Baseboard_0/LogServices/EventLog/Entries
```

默认最多读取 50 条，失败时不自动重试，以减少 BMC 压力。若 BMC 返回 HTTP 501/503，页面会显示“日志读取失败，无法判断是否有日志”，不会误报为空日志。

## GPU 显存指标

GPU DRAM 按 `GPU_x_DRAM_y` 标识为“GPU 显存”，并读取对应的 `MemoryMetrics`。例如：

```text
/redfish/v1/Systems/HGX_Baseboard_0/Memory/GPU_1_DRAM_0/MemoryMetrics
```

页面会展示带宽利用率、容量利用率、运行频率、生命周期及原始 JSON 等字段。非 GPU DRAM 资源（例如 `HGX_Baseboard_0` 系统资源）不显示 `MemoryMetrics` 区域；失效资源链接的 HTTP 错误会作为独立警告保留。

## 清除日志警告

ClearLog 是**不可撤销的破坏性操作**。执行前建议先导出 JSON 备份。

- 仅在资源声明 `LogService.ClearLog` 时显示“清除日志”按钮。
- 必须先在确认对话框中明确确认。
- 仅向同源的 `LogService.ClearLog` 目标发送一次 `POST {}`，不自动重试。
- ClearLog 功能不会自动重试或执行其他日志相关 Action。

## 电源与 BMC 操作

当系统资源声明 `ComputerSystem.Reset` 时，整机摘要工具栏会显示五个 Material 图标按钮：

- `On`：开机。
- `GracefulShutdown`：正常关机。
- `ForceOff`：强制断电。
- `ForceRestart`：强制重启。
- `PowerCycle`：断电后重新上电。

每次执行前都必须二次确认。应用仅向同源的 `/Actions/ComputerSystem.Reset` 发送对应 `ResetType`，不会自动重试，也不会执行其他电源相关 Action。强制断电、重启和电源循环可能中断业务或导致数据丢失。

### 重启 BMC

仅当 `/redfish/v1/Managers/Self` 声明 `Manager.Reset` 时，同一工具栏会显示“重启 BMC”。如果 Manager 集合中未包含 Self，应用仅额外检查一次该资源；未提供此 Action 时不显示按钮。应用不会回退到 `HGX_BMC_0` 等其他管理控制器，避免在多控制器设备上误重启非主 BMC。

该操作只重启 Self 代表的主 BMC 管理控制器，不重启服务器操作系统。执行前会显示警告和目标地址，确认后仅向同源的 `/redfish/v1/Managers/Self/Actions/Manager.Reset` 发送一次 `POST {"ResetType":"ForceRestart"}`，不自动重试。BMC 重启期间，Redfish、KVM 和电源控制可能暂时不可用，请稍后刷新或重新连接。

## 远程 KVM（Windows）

在 Windows 版本中打开“远程 KVM”（WinUI）或“Native KVM”（Avalonia），应用会使用当前主机的凭据创建 MegaRAC SP-X 会话，获取 `/api/kvm/token`，再直接连接 `/kvm` WebSocket。页面不创建 WebView，也不调用原 BMC HTML5 控制台。

- C# 客户端负责 HTTP 会话、IVTP 验证、连续包解析、视频分片重组、保活和 USB HID 输入。
- 原生 Go 解码模块将 ASPEED VQ/JPEG/RC4 视频流转换为 BGRA 帧，由 WinUI 或 Windows Avalonia 直接显示，支持最高 4096×4096 分辨率。
- 键盘使用 US HID 用法码，鼠标使用绝对坐标；远程输入会直接控制操作系统，请确认当前主机和操作内容。
- 自签名证书和自定义 CA 设置与 Redfish 连接共用；HTTP 连接不会被加密。
- 点击“重新连接”会停止当前会话并重新登录；离开页面会关闭视频连接并尝试注销 HTTP 会话。
- BMC 启动初期或网络中断时，最多自动尝试三次连接，退避间隔为 3 秒和 8 秒；认证或协议拒绝不会自动重试。
- 当前协议适配 MegaRAC SP-X，不代表其他 BMC 厂商也兼容。标准 Redfish 的 `GraphicalConsole` 仅用于能力确认，不提供视频帧。
- 强制键鼠加密协商暂未实现；遇到此类控制包会显示提示，不会误报键鼠可用。

## Windows（Avalonia，x64）

**下载：** [BMC.RedfishViewer-Avalonia-win-x64.exe](https://github.com/IcingTomato/BMC.RedfishViewer/releases/download/v1.4.2/BMC.RedfishViewer-Avalonia-win-x64.exe)

SHA-256：`f1fe88f22f535e43d3e46907d282ebaebdf1d7451be2101d1e6b3d31027a0b08`

适用于 Windows 10 1809 x64 或更高版本。单文件已包含 .NET、Avalonia 和原生 KVM 解码器，无需安装 Visual Studio、.NET、Go、Python、浏览器、Windows App SDK 或 WebView2。

多 IP 连接后，可通过顶部下拉框选择主机；切换时会刷新整机摘要，并在打开日志、部件和资源页面时读取新主机数据，KVM 也会使用当前选中的主机。

除 Redfish 查询、日志、部件和资源浏览外，此版本还提供 **Native KVM**：直接通过 IVTP 接收 ASPEED 视频，并通过 USB HID 发送键鼠输入，不加载 BMC 网页。协议适配 MegaRAC SP-X；遇到其他 KVM 会话时会等待权限协商，只有只读权限时不会发送键鼠。

![Windows Avalonia 原生 KVM](docs/images/avalonia-kvm-windows.png)

从源码构建 Windows Avalonia 单文件：

```powershell
dotnet publish Mac/BMC.RedfishViewer.Mac.csproj -c Release -r win-x64 --self-contained true `
  -p:PublishSingleFile=true `
  -p:EnableCompressionInSingleFile=true `
  -p:IncludeNativeLibrariesForSelfExtract=true `
  -p:IncludeAllContentForSelfExtract=true `
  -p:DebugType=None `
  -o Mac/publish/win-x64
```

输出为 `Mac/publish/win-x64/BMC.RedfishViewer.exe`，发布文件名为 `BMC.RedfishViewer-Avalonia-win-x64.exe`。

## macOS（Avalonia，ARM64）

`Mac/` 是独立的 Avalonia 12.2.1 项目，复用 Redfish 客户端、模型和 ViewModel，可构建 Windows、macOS 和 Linux 版本。当前包含连接与主机、整机摘要、日志中心、部件信息、资源浏览器，以及系统电源操作和 `Managers/Self` 的 BMC 重启。WinUI 的 IVTP 原生 KVM 解码链路已接入 Windows Avalonia；macOS 和 Linux 版本仍不提供远程 KVM。

```powershell
dotnet publish Mac/BMC.RedfishViewer.Mac.csproj -c Release -r osx-arm64 --self-contained true `
  -p:PublishSingleFile=true `
  -p:EnableCompressionInSingleFile=true `
  -p:IncludeNativeLibrariesForSelfExtract=true `
  -p:IncludeAllContentForSelfExtract=true `
  -p:DebugType=None `
  -o Mac/publish/osx-arm64
```

打包结果为 `Mac/publish/BMC.RedfishViewer-macos-arm64.zip`，内含 `BMC Redfish Viewer.app`。应用未签名、未公证，且本仓库的 Windows 构建环境无法执行 macOS 实机运行验证。请在目标 Mac 上验证启动、Gatekeeper 提示和实际 BMC 操作。

### macOS 提示“已损毁，无法打开”

这通常是未签名包被 Gatekeeper 隔离，不一定是 Mach-O 文件损坏。先核对 ZIP 的 SHA-256 是否为 `991FE15482CAAD51521579051A51BBEB099C8649C9F2720558CC55DEE9F52866`，再仅对该应用执行 ad-hoc 签名并移除隔离属性：

```bash
APP="/path/to/BMC Redfish Viewer.app"
codesign --force --deep --sign - "$APP"
xattr -dr com.apple.quarantine "$APP"
open "$APP"
```

将 `/path/to/` 替换为 `.app` 所在目录。不要全局关闭 Gatekeeper；不要使用来源不明的包。若有 Apple Developer ID，可改用正式签名和公证流程。

## Linux（Avalonia，x86_64 AppImage）

**下载：** [BMC.RedfishViewer-x86_64.AppImage](https://github.com/IcingTomato/BMC.RedfishViewer/releases/download/v1.3.0/BMC.RedfishViewer-x86_64.AppImage)

SHA-256：`f0a96e34900fb46ea621ceffba7da8521f6448f4e76044c069a907487cb63df5`

本地构建输出为 `Mac/publish/linux-x64/BMC.RedfishViewer-x86_64.AppImage`。应用及 .NET 运行时均包含在包内，不需要另装 .NET。功能与 Avalonia macOS 版本一致，不提供原生 KVM。

目标环境为使用 glibc 的 x86_64 Linux 桌面，支持 X11；Wayland 会话可通过 XWayland 运行。系统需提供常规 X11、字体配置和图形驱动库，AppImage 不包含操作系统图形驱动。已在 Ubuntu 18.04 x86_64 的 X11 环境中验证启动、实际 BMC 连接及 HGX 日志读取。

```bash
chmod +x BMC.RedfishViewer-x86_64.AppImage
./BMC.RedfishViewer-x86_64.AppImage
```

如果系统没有可用的 FUSE，可直接使用内置的解包运行方式，无需安装 FUSE：

```bash
./BMC.RedfishViewer-x86_64.AppImage --appimage-extract-and-run
```

需要 .NET SDK 10.0 和 AppImage 打包工具。在 Linux 上，将 `appimagetool` 放入 `PATH`，或通过 `APPIMAGETOOL` 指定其路径；也支持使用 `mksquashfs` 配合自动下载的官方 Type 2 runtime：

```bash
bash Mac/Packaging/Linux/build-appimage.sh
```

Windows Git Bash 构建可通过 `GENSQUASHFS` 指定 squashfs-tools-ng 的 `gensquashfs.exe`。打包脚本仅操作 `Mac/publish/linux-x64/` 下的构建产物。

## 从源码构建

需要 .NET SDK 10.0。

```powershell
dotnet build -p:Platform=x64
```

生成压缩的单文件 Release：

```powershell
dotnet publish -c Release -r win-x64 --self-contained true `
  -p:Platform=x64 `
  -p:PublishSingleFile=true `
  -p:EnableMsixTooling=true `
  -p:IncludeNativeLibrariesForSelfExtract=true `
  -p:IncludeAllContentForSelfExtract=true `
  -p:EnableCompressionInSingleFile=true `
  -p:DebugType=None `
  -o publish/single-file
```

输出文件：

```text
publish/single-file/BMC.RedfishViewer.exe
```

### 重新构建原生解码器

项目已包含编译好的 `Native/KvmCodec.exe`，正常构建 WinUI 不需要安装 Go。只有修改 `Native/KvmCodec` 中的 Go 源码时，才需要 Go 1.24.5 或更高版本：

```powershell
cd Native/KvmCodec
go build -trimpath -ldflags "-s -w" -o ../KvmCodec.exe .
```

## 项目结构

```text
Controls/       Material 图标控件
Converters/     XAML 状态转换器
Models/         Redfish 与展示模型
Services/       HTTP、Redfish 发现、会话、导出与设置
Services/Kvm/   原生 IVTP、WebSocket、USB HID 与解码进程接口
Native/KvmCodec/ Go ASPEED 视频解码器及第三方许可证
ViewModels/     各页面的 MVVM 状态和命令
Assets/         应用与 Material 图标
*.xaml          WinUI 页面和窗口
```

## 第三方资源

- Material Design / Pictogrammers 图标许可证见 [`Assets/Material/LICENSE.txt`](Assets/Material/LICENSE.txt)。
- 原生 ASPEED 解码器及 HID 格式参考 [`BadCoder1337/rd450x-console`](https://github.com/BadCoder1337/rd450x-console)（MIT，Anton Musin），许可证见 [`Native/KvmCodec/LICENSE.txt`](Native/KvmCodec/LICENSE.txt) 和 [`Services/Kvm/LICENSE.txt`](Services/Kvm/LICENSE.txt)。
- 应用图标来自 Windows 自带的 `netcenter.dll`，其使用仍受 Microsoft 相应条款约束。
- MIT 许可证适用于本项目原创源码，不改变第三方组件及资源的原始许可证。

## License

[MIT License](LICENSE)
