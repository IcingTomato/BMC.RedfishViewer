# BMC Redfish Viewer

A **100% Pure Go** cross-platform BMC & Redfish management desktop client built with **Gio (`gioui.org v0.10.3`)**, featuring an **elementary OS (Pantheon / Granite)** light desktop UI, embedded **Inter v4.1 + Adwaita Mono** typography, **Android Material Design** monochrome symbolic icons, and an **in-process pure-Go ASPEED IVTP Native KVM** decoder.

- **Low memory & small single binary**: GPU-accelerated native rendering via Gio (~17 MB binary, zero Electron, zero WebView, zero .NET runtime).
- **Cross-platform (Linux / Windows / macOS)**: Direct MegaRAC SP-X IVTP WebSocket + in-process ASPEED VQ/JPEG/RC4 decoder and USB HID keyboard/mouse (no external `KvmCodec.exe`).
- **Real-BMC compatible Redfish engine**: Forces HTTP/1.1 (`ForceAttemptHTTP2: false`), broad enterprise BMC TLS cipher compatibility (TLS 1.0+ when allowing self-signed), custom CA PEM bundles with intermediate chain verification, default Basic Auth with Session/Auto fallback, `$expand=.($levels=1)` fast path, and `TailFirst` newest-N log slicing.
- **Author**: [Github@IcingTomato](https://github.com/IcingTomato) · [icing.fun](https://icing.fun)
- **License**: [MIT License](LICENSE)

> **Note**: The legacy C# WinUI 3 / Avalonia implementation remains preserved in git history prior to `v2.0.0`.

## Key Features

- **Connection & Hosts**: Single IPs, **hyphenated hostnames** (e.g., `bmc-node-01.lab`), IPv4/IPv6 ranges, CIDR, and credential files (CSV, Tab, or spaces, supporting both IPs and hostnames). Keeps password on failed attempts; never persists passwords to disk. One-click **Allow Self-Signed & Retry** on TLS errors.
- **Overview**: Service Root, Systems, Chassis, and Managers in a clean HeaderBar + SourceList + Master-Detail card layout with health badges. Power actions (`On`, `GracefulShutdown`, `ForceOff`, `ForceRestart`, `PowerCycle`) and BMC restart (`Manager.Reset`, preferring `/Managers/Self` and never auto-selecting `HGX_BMC*`) behind confirmation dialogs.
- **Native KVM (Linux / Windows / macOS)**: Triple-buffered `image.RGBA` GPU rendering with cached texture upload, aspect-fit mouse coordinate mapping, fractional trackpad scroll accumulator, focus-aware HID key capture with release-all on focus loss, `Ctrl+Alt+Del` shortcut, encryption-packet safety guard, and automatic transient reconnects.
- **Log Center**: Selectable dropdown menus for mode (`IPMI SEL`, strict `HGX Logs`, `All Services`), log service, and severity. Reads both top-level and `Links.OriginOfCondition` (HGX/OpenBMC `LogEntry.v1_9_0+`). Local-timezone time filtering, instant client search, newest-N `TailFirst` slicing, and UTF-8 TXT / raw JSON export.
- **Components**: 18 Redfish hardware categories with virtualized lists, full multi-line property key display (no truncation), and concurrent GPU DRAM `MemoryMetrics` loading (shown strictly for GPU DRAM resources; included in both TXT and JSON exports).
- **Resource Browser**: Dynamic JSON explorer with link navigation, rollback-safe Back history, cache-bypassing `Sync`, Properties / Raw JSON tabs, clipboard copy, and confirmation-gated `LogService.ClearLog`.
- **Native OS File Pickers & Built-in File Browser**:
  - **Linux**: XDG Desktop Portal (`org.freedesktop.portal.FileChooser` via PyGObject/DBus), `zenity`, `kdialog`, or `yad`, plus a built-in Pure-Go GUI File Browser fallback when no external dialog is available.
  - **Windows**: Zero-CGO `comdlg32.dll` native file dialog.
  - **macOS**: Finder file chooser via `osascript`.
- **Responsive Windowed Layout**: Adapts sidebar width, master list width, card padding, toggles, and multi-field parameter rows cleanly when resized.

## Downloads (Releases)

Prebuilt binaries are published on [GitHub Releases](https://github.com/IcingTomato/BMC.RedfishViewer/releases):
- **Linux (x86_64)**: `bmc-redfish-viewer-linux-amd64.tar.gz`
- **Windows (x86_64)**: `bmc-redfish-viewer-windows-amd64.exe`
- **macOS (Apple Silicon / arm64)**: `bmc-redfish-viewer-macos-arm64.zip`
- **macOS (Intel / amd64)**: `bmc-redfish-viewer-macos-amd64.zip`
- Checksums: `SHA256SUMS.txt`

### macOS Unsigned App Note

macOS builds are ad-hoc signed and not notarized. If Gatekeeper blocks launching `BMC Redfish Viewer.app`, verify `SHA256SUMS.txt` and run:

```bash
APP="/path/to/BMC Redfish Viewer.app"
xattr -dr com.apple.quarantine "$APP"
codesign --force --deep --sign - "$APP"
open "$APP"
```

Do not disable Gatekeeper globally.

## Local Environment & Build

This repository uses a self-contained Go toolchain inside `.tools/go` (configured via `Makefile`, keeping your system global environment untouched).

```bash
# Run vet checks
make vet

# Run unit & race-detector tests
make test

# Build Linux native binary (uses OpenGL/EGL via -tags novulkan)
make build

# Run directly
make run

# Cross-compile pure-Go Windows x64 executable (zero CGO)
make build-windows
```

Outputs are placed in `dist/`:
- `dist/bmc-redfish-viewer` (Linux x86_64)
- `dist/bmc-redfish-viewer-windows-amd64.exe` (Windows x86_64)

## Project Structure

```text
cmd/bmc-redfish-viewer/   Application entrypoint & Gio event loop
internal/
  config/                 Connection settings persistence (never saves passwords)
  export/                 UTF-8 TXT & JSON formatters (including GPU MemoryMetrics)
  hostparse/              Hostname, IP range, CIDR & credential file parser
  kvm/                    IVTP WebSocket client, IUSB HID input & embedded ASPEED codec
  platform/               Zero-CGO OS file dialogs (Portal/zenity/comdlg32/osascript) & font loader
  redfish/                HTTP/1.1 Redfish client, TLS compatibility, Session/Basic auth, CA chain, services
  ui/metro/               elementary OS (Pantheon / Granite) palette, icons, animations & widgets
  app/                    App state controller, responsive shell, 6 views & built-in GUI file browser
assets/                   Application icon resources
.github/workflows/        Multi-platform release automation (Linux, Windows, macOS arm64/amd64)
```

## Third-Party Notices

- ASPEED video decoder and HID wire format derived from [`BadCoder1337/rd450x-console`](https://github.com/BadCoder1337/rd450x-console) (MIT, Anton Musin); see [`internal/kvm/codec/LICENSE.txt`](internal/kvm/codec/LICENSE.txt) and [`internal/kvm/LICENSE.txt`](internal/kvm/LICENSE.txt).
- Built with [Gio](https://gioui.org/), [gorilla/websocket](https://github.com/gorilla/websocket), and Material Design icons from [`golang.org/x/exp/shiny/materialdesign/icons`](https://pkg.go.dev/golang.org/x/exp/shiny/materialdesign/icons).
- Embedded fonts: [Inter v4.1](https://rsms.me/inter/) and Adwaita Mono.
