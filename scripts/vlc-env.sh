# Source with TARGET set to GOOS. VLC_SDK points to target headers and libraries.
export CGO_ENABLED=1
case "$TARGET" in
  darwin) VLC_SDK=${VLC_SDK:-/Applications/VLC.app/Contents/MacOS} ;;
  windows|linux) : "${VLC_SDK:?Set VLC_SDK to the VLC SDK for this target}" ;;
  *) printf 'Unsupported platform: %s\n' "$TARGET" >&2; exit 2 ;;
esac
VLC_SDK=$(cd "$VLC_SDK" && pwd)

# Go parses quoted fields in CGO_* variables. Quote paths that may contain spaces.
case "$TARGET" in
  windows)
    export CGO_CFLAGS="\"-I$VLC_SDK/sdk/include\""
    export CGO_LDFLAGS="\"$VLC_SDK/sdk/lib/libvlc.lib\""
    ;;
  *)
    export CGO_CFLAGS="\"-I$VLC_SDK/include\""
    export CGO_LDFLAGS="\"-L$VLC_SDK/lib\" -lvlc \"${VLC_RPATH:--Wl,-rpath,$VLC_SDK/lib}\""
    ;;
esac
