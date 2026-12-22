#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
TARGET=$(go env GOOS)
source scripts/vlc-env.sh
if [[ $TARGET == darwin ]]; then
  export VLC_PLUGIN_PATH="$VLC_SDK/plugins"
elif [[ $TARGET == linux ]]; then
  export VLC_PLUGIN_PATH="$VLC_SDK/lib/vlc/plugins"
  export LD_LIBRARY_PATH="$VLC_SDK/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
fi
go vet ./...
go tool viva vet
go test -count=1 ./...
