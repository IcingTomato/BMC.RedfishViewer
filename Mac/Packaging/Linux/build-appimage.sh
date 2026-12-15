#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$ROOT"

OUT="Mac/publish/linux-x64"
APPDIR="$OUT/BMC.RedfishViewer.AppDir"
IMAGE="$OUT/BMC.RedfishViewer-x86_64.AppImage"
SQUASHFS="$OUT/BMC.RedfishViewer.squashfs"
rm -rf "$APPDIR"
mkdir -p "$APPDIR/usr/bin" "$APPDIR/usr/share/icons/hicolor/256x256/apps" "$APPDIR/usr/share/applications"

dotnet publish Mac/BMC.RedfishViewer.Mac.csproj -c Release -r linux-x64 --self-contained true \
  -p:PublishSingleFile=true \
  -p:EnableCompressionInSingleFile=true \
  -p:IncludeNativeLibrariesForSelfExtract=true \
  -p:IncludeAllContentForSelfExtract=true \
  -p:DebugType=None \
  -o "$APPDIR/usr/bin"

cp Mac/Packaging/Linux/AppRun "$APPDIR/AppRun"
cp Mac/Packaging/Linux/bmc-redfish-viewer.desktop "$APPDIR/bmc-redfish-viewer.desktop"
cp Mac/Packaging/Linux/bmc-redfish-viewer.desktop "$APPDIR/usr/share/applications/bmc-redfish-viewer.desktop"
cp Assets/AppIcon.png "$APPDIR/.DirIcon"
cp Assets/AppIcon.png "$APPDIR/bmc-redfish-viewer.png"
cp Assets/AppIcon.png "$APPDIR/usr/share/icons/hicolor/256x256/apps/bmc-redfish-viewer.png"
chmod 0755 "$APPDIR/AppRun" "$APPDIR/usr/bin/BMC.RedfishViewer"

if command -v appimagetool >/dev/null 2>&1; then
  ARCH=x86_64 appimagetool --no-appstream "$APPDIR" "$IMAGE"
elif [[ -n "${APPIMAGETOOL:-}" ]]; then
  ARCH=x86_64 "$APPIMAGETOOL" --appimage-extract-and-run --no-appstream "$APPDIR" "$IMAGE"
else
  RUNTIME="${APPIMAGE_RUNTIME:-artifacts/appimage-tools/runtime-x86_64}"
  if [[ ! -f "$RUNTIME" ]]; then
    mkdir -p "$(dirname "$RUNTIME")"
    curl --fail --location --output "$RUNTIME" \
      https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-x86_64
  fi
  rm -f "$IMAGE" "$SQUASHFS"
  if command -v mksquashfs >/dev/null 2>&1; then
    mksquashfs "$APPDIR" "$SQUASHFS" -root-owned -noappend -no-xattrs -no-exports \
      -comp zstd -b 131072 -mkfs-time 0
  elif [[ -n "${GENSQUASHFS:-}" ]]; then
    "$GENSQUASHFS" --pack-dir "$APPDIR" --pack-file Mac/Packaging/Linux/appdir-files \
      --force --all-root --compressor zstd --block-size 131072 \
      --defaults uid=0,gid=0,mtime=0,mode=0755 "$SQUASHFS"
  else
    echo "Install appimagetool or squashfs-tools, or set APPIMAGETOOL/GENSQUASHFS." >&2
    exit 1
  fi
  cat "$RUNTIME" "$SQUASHFS" > "$IMAGE"
  chmod 0755 "$IMAGE"
fi

sha256sum "$IMAGE"
