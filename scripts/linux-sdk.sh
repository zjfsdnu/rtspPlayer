#!/usr/bin/env bash
# Build VLC with the upstream Live555 contribution on Debian 12 amd64.
set -euo pipefail
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
  printf 'Run this recipe on Debian 12 or later, x86-64.\n' >&2
  exit 2
fi
: "${VLC_SOURCE_ARCHIVE:?Set VLC_SOURCE_ARCHIVE to the VLC 3.0.24 source archive}"
sdk=${1:?Supply an empty directory for the VLC SDK}
mkdir -p "$sdk"
sdk=$(cd "$sdk" && pwd)
if [[ -n $(ls -A "$sdk") ]]; then
  printf 'Linux SDK destination must be empty: %s\n' "$sdk" >&2
  exit 2
fi
checksum=$(sha256sum "$VLC_SOURCE_ARCHIVE")
[[ ${checksum%% *} == e7cab503d1d7d5849b89d2cf0e1ee60d0ef6d012407791b644b9cfc0cc225fdf ]]
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
jobs=${RTSP_BUILD_JOBS:-$(nproc)}
tar -xf "$VLC_SOURCE_ARCHIVE" -C "$scratch"
src="$scratch/vlc-3.0.24"

# Request the specific contribution target so the desktop application does
# not inherit all of VLC's optional dependency builds.
mkdir "$src/contrib/native"
(
  cd "$src/contrib/native"
  ../bootstrap --prefix="$scratch/live555"
  make -j"$jobs" .live555
)

mkdir "$scratch/build"
(
  cd "$scratch/build"
  export PKG_CONFIG_PATH="$scratch/live555/lib/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
  "$src/configure" --prefix="$sdk" --libdir="$sdk/lib" \
    --enable-live555 --enable-avcodec --enable-avformat --enable-swscale \
    --enable-pulse --enable-alsa --disable-vlc --disable-qt --disable-skins2 \
    --disable-lua --disable-nls --disable-dbus --disable-xcb --disable-wayland \
    --disable-dvdread --disable-dvdnav --disable-sout
  make -j"$jobs"
  make install
)
plugins="$sdk/lib/vlc/plugins"
for plugin in live555 vmem avcodec pulse alsa; do
  if [[ -z $(find "$plugins" -name "lib${plugin}_plugin.so" -print -quit) ]]; then
    printf 'Required VLC plugin is missing: %s\n' "$plugin" >&2
    exit 1
  fi
done

# Resolve ELF dependencies using the same search path as the shipped launcher.
# Leave glibc and its loader to the target OS.
mkdir "$sdk/licenses"
export LD_LIBRARY_PATH="$sdk/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
while IFS= read -r library; do
  references=$(ldd "$library")
  if [[ $references == *'not found'* ]]; then
    printf 'Missing dependency for %s\n%s\n' "$library" "$references" >&2
    exit 1
  fi
  while IFS= read -r dependency; do
    name=$(basename "$dependency")
    case "$dependency" in "$sdk/"*) continue ;; esac
    case "$name" in
      ld-linux*|libc.so.*|libm.so.*|libpthread.so.*|libdl.so.*|librt.so.*|libresolv.so.*|libutil.so.*)
        continue ;;
    esac
    if [[ ! -e "$sdk/lib/$name" ]]; then
      cp -L "$dependency" "$sdk/lib/$name"
      # Debian provides the upstream license and package-specific notices here.
      package=$(dpkg-query -S "$dependency" 2>/dev/null | head -1 | cut -d: -f1 || true)
      if [[ -z $package ]]; then
        canonical=$(realpath "$dependency")
        package=$(dpkg-query -S "$canonical" 2>/dev/null | head -1 | cut -d: -f1 || true)
      fi
      if [[ -r "/usr/share/doc/$package/copyright" ]]; then
        cp "/usr/share/doc/$package/copyright" "$sdk/licenses/$package"
      fi
    fi
  done < <(awk '$2 == "=>" && $3 ~ /^\// { print $3 }' <<< "$references")
done < <(find "$sdk/lib" -type f \( -name '*.so' -o -name '*.so.*' \))
