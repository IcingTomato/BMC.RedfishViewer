# NVL72.RedfishViewer

一个面向 NVL72 / GB200 / GB300 管理场景的 Windows Redfish 查看器。使用 C# 与 WinUI 3 编写，支持多 BMC 查询、日志分析、GPU 显存指标和完整资源浏览。

- **下载即用：** [NVL72.RedfishViewer v1.0.0](https://github.com/IcingTomato/NVL72.RedfishViewer/releases/tag/v1.0.0)
- **作者：** [Github@IcingTomato](https://github.com/IcingTomato) · [icing.fun](https://icing.fun)
- **许可证：** [MIT License](LICENSE)

## 主要功能

- **多 BMC 连接**：支持单个主机、地址列表、IPv4/IPv6 范围、CIDR 和凭据文件。
- **整机摘要**：查看 Service Root、Systems、Chassis、Managers、型号、序列号、电源和健康状态。
- **日志中心**：查询 IPMI SEL、HGX 和其他日志服务，支持时间范围、级别、数量和文本筛选。
- **部件信息**：浏览 CPU、GPU、内存、存储、网络、PCIe、BIOS、风扇、电源、传感器、固件、账号、证书、事件和任务。
- **GPU 显存**：单独识别 GPU DRAM，读取并展示 `MemoryMetrics`，不与系统内存混淆。
- **资源浏览器**：逐层查看 Redfish 动态 JSON、集合成员、分页、链接和原始 JSON。
- **导出**：导出 UTF-8 文本和原始 JSON。
- **ClearLog**：在资源明确声明 `LogService.ClearLog` 时，可通过确认对话框清除对应日志。
- **Material Design 图标**：界面使用扁平图标，密码框支持显示/隐藏。

## 界面截图

### 连接与主机

支持 HTTPS、自签名证书、自定义 CA、并发连接、逐机错误显示，以及密码显示/隐藏。

![连接与主机](docs/images/connection.png)

### 日志中心

筛选区域可以展开或收起，HGX 使用固定日志来源，避免扫描其他日志服务。

![日志中心](docs/images/logs.png)

### ClearLog Action

应用只执行资源明确声明的 `LogService.ClearLog`，不会执行重启、固件更新或其他 Action。

![ClearLog Action](docs/images/clear-log.png)

## 下载与运行

### 系统要求

- Windows 10 1809（build 17763）或更高版本，x64。
- 无需安装 Python、.NET Runtime、Visual Studio 或 Windows App SDK。
- 下载 Release 中的 `NVL72.RedfishViewer.exe`，直接运行即可。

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

页面会展示带宽利用率、容量利用率、运行频率、生命周期及原始 JSON 等字段。

## 清除日志警告

ClearLog 是**不可撤销的破坏性操作**。执行前建议先导出 JSON 备份。

- 仅在资源声明 `LogService.ClearLog` 时显示“清除日志”按钮。
- 必须先在确认对话框中明确确认。
- 仅向同源的 `LogService.ClearLog` 目标发送一次 `POST {}`，不自动重试。
- 其他 Redfish Action 不会执行。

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
publish/single-file/NVL72.RedfishViewer.exe
```

## 项目结构

```text
Controls/       Material 图标控件
Converters/     XAML 状态转换器
Models/         Redfish 与展示模型
Services/       HTTP、Redfish 发现、会话、导出与设置
ViewModels/     各页面的 MVVM 状态和命令
Assets/         应用与 Material 图标
*.xaml          WinUI 页面和窗口
```

## 第三方资源

- Material Design / Pictogrammers 图标许可证见 [`Assets/Material/LICENSE.txt`](Assets/Material/LICENSE.txt)。
- 应用图标来自 Windows 自带的 `netcenter.dll`，其使用仍受 Microsoft 相应条款约束。
- MIT 许可证适用于本项目原创源码，不改变第三方组件及资源的原始许可证。

## License

[MIT License](LICENSE)
