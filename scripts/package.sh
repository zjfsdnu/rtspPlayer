#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

TARGET=${1:-$(go env GOOS)}
case "$TARGET" in
  darwin) arch=arm64; target_name=macos-arm64 ;;
  windows|linux) arch=amd64; target_name=$TARGET-amd64 ;;
  *) printf 'Usage: %s [darwin|windows|linux]\n' "$0" >&2; exit 2 ;;
esac

vlc_version=3.0.24
viva_version=$(go list -m -f '{{.Version}}' github.com/vivaui/viva)
output=${RTSP_DIST:-$PWD/dist}
mkdir -p "$output"
output=$(cd "$output" && pwd)
stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
package_root="$stage/RTSPPlayer"
mkdir -p "$package_root"

case "$TARGET" in
  darwin) VLC_RPATH='-Wl,-rpath,@executable_path/../Frameworks/VLC/lib' ;;
  linux) VLC_RPATH='-Wl,-rpath,$ORIGIN/vlc/lib' ;;
esac
source scripts/vlc-env.sh
VLC_SDK=$(cd "$VLC_SDK" && pwd)
export GOOS=$TARGET GOARCH=$arch

copy_notices() {
  local dest=$1
  mkdir -p "$dest/licenses"
  cp README.md "$dest"
  mkdir -p "$dest/docs/images"
  cp docs/images/rtsp-player-live.png "$dest/docs/images/"
  cp "$(go list -m -f '{{.Dir}}' github.com/vivaui/viva)/LICENSE" "$dest/licenses/VIVA-LICENSE"
  cp "$(go list -m -f '{{.Dir}}' github.com/vivaui/viva)/THIRD_PARTY_NOTICES.md" "$dest/licenses/VIVA-NOTICES.md"
  if [[ -n ${VLC_SOURCE_ARCHIVE:-} ]]; then
    local sha e
    sha=$(shasum -a 256 "$VLC_SOURCE_ARCHIVE")
    if [[ ${sha%% *} != e7cab503d1d7d5849b89d2cf0e1ee60d0ef6d012407791b644b9cfc0cc225fdf ]]; then
      printf 'VLC source checksum mismatch\n' >&2
      exit 1
    fi
    for e in COPYING COPYING.LIB AUTHORS THANKS; do
      tar -xOf "$VLC_SOURCE_ARCHIVE" "vlc-$vlc_version/$e" > "$dest/licenses/VLC-$e"
    done
  else
    printf 'Set VLC_SOURCE_ARCHIVE to the official VLC %s source tar.xz.\n' "$vlc_version" >&2
    exit 2
  fi
  cat > "$dest/licenses/VLC-SOURCE.md" <<NOTICE
# libVLC $vlc_version

The engine and its plugins are redistributed as separate shared libraries.
Their licenses and attribution are listed in this directory. The VLC source
archive for this release is available from the
[VideoLAN release directory](https://download.videolan.org/pub/videolan/vlc/$vlc_version/).

The source archive SHA-256 is e7cab503d1d7d5849b89d2cf0e1ee60d0ef6d012407791b644b9cfc0cc225fdf.
NOTICE
}

case "$TARGET" in
  darwin)
    if [[ $(uname -s) != Darwin || $(uname -m) != arm64 ]]; then
      printf 'Build the macOS package on an Apple Silicon Mac.\n' >&2
      exit 2
    fi
    app="$package_root/RTSPPlayer.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Frameworks/VLC"
    ditto "$VLC_SDK/lib" "$app/Contents/Frameworks/VLC/lib"
    ditto "$VLC_SDK/plugins" "$app/Contents/Frameworks/VLC/plugins"
    for framework in "$VLC_SDK/../Frameworks/"*.framework; do
      if [[ -d $framework ]]; then ditto "$framework" "$app/Contents/Frameworks/$(basename "$framework")"; fi
    done
    cat > "$app/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>RTSPPlayer</string>
<key>CFBundleIdentifier</key><string>local.rtspplayer.desktop</string>
<key>CFBundleName</key><string>RTSP Player</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>0.1.0</string>
<key>CFBundleVersion</key><string>1</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSLocalNetworkUsageDescription</key><string>RTSP Player connects to the cameras and RTSP servers you enter.</string>
</dict></plist>
PLIST
    go build -trimpath -ldflags='-s -w' -o "$app/Contents/MacOS/RTSPPlayer" .
    codesign --force --sign "${RTSP_MAC_SIGN_IDENTITY:--}" "$app"
    codesign --verify --strict "$app"
    binary="$app/Contents/MacOS/RTSPPlayer"
    ;;
  windows)
    cp "$VLC_SDK/"*.dll "$package_root/"
    cp -R "$VLC_SDK/plugins" "$package_root/"
    binary="$package_root/RTSPPlayer.exe"
    go build -trimpath -ldflags='-s -w -H windowsgui -extldflags=-Wl,--subsystem,windows' -o "$binary" .
    ;;
  linux)
    if [[ -z $(find "$VLC_SDK/lib/vlc/plugins" -name liblive555_plugin.so -print -quit 2>/dev/null) ]]; then
      printf 'Linux VLC_SDK must contain lib/vlc/plugins and the shared-library dependency closure.\n' >&2
      exit 2
    fi
    mkdir -p "$package_root/vlc"
    cp -R "$VLC_SDK/lib" "$package_root/vlc/"
    if [[ -d "$VLC_SDK/licenses" ]]; then cp -R "$VLC_SDK/licenses" "$package_root/"; fi
    go build -trimpath -ldflags='-s -w' -o "$package_root/RTSPPlayer-bin" .
    binary="$package_root/RTSPPlayer-bin"
    # Set the runtime search path for indirect dependencies loaded by plugins.
    cat > "$package_root/RTSPPlayer" <<'LAUNCHER'
#!/bin/sh
set -eu
dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
export VLC_PLUGIN_PATH="$dir/vlc/lib/vlc/plugins"
export LD_LIBRARY_PATH="$dir/vlc/lib"
exec "$dir/RTSPPlayer-bin" "$@"
LAUNCHER
    chmod +x "$package_root/RTSPPlayer"
    ;;
esac

copy_notices "$package_root"
sha=$(shasum -a 256 "$binary")
cat > "$package_root/BUILD_INFO.md" <<INFO
# RTSP Player 0.1.0

- Platform $target_name
- Toolchain $(go version)
- Viva $viva_version
- libVLC $vlc_version
- Built $(date -u '+%Y-%m-%dT%H:%M:%SZ')
- Executable SHA-256 ${sha%% *}
INFO

case "$TARGET" in
  darwin)
    artifact="RTSPPlayer-$target_name.dmg"
    ln -s /Applications "$package_root/Applications"
    hdiutil create -ov -fs HFS+ -volname "RTSP Player" -format UDZO -srcfolder "$package_root" "$stage/$artifact"
    ;;
  windows)
    artifact="RTSPPlayer-$target_name.zip"
    (cd "$stage" && zip -q -r "$artifact" RTSPPlayer)
    ;;
  linux)
    artifact="RTSPPlayer-$target_name.tar.gz"
    COPYFILE_DISABLE=1 tar -czf "$stage/$artifact" -C "$stage" RTSPPlayer
    ;;
esac
mv "$stage/$artifact" "$output/$artifact"
cp "$package_root/BUILD_INFO.md" "$output/BUILD_INFO-$target_name.md"
(
  cd "$output"
  shasum -a 256 RTSPPlayer-*.* BUILD_INFO-*.md | LC_ALL=C sort > SHA256SUMS
  shasum -a 256 -c SHA256SUMS
)
