#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
TARGET=$(go env GOOS)
source scripts/vlc-env.sh
if [[ $TARGET == darwin ]]; then export VLC_PLUGIN_PATH="$VLC_SDK/plugins"; fi

scratch=$(mktemp -d)
children=()
stop_fixture() {
  for child in ${children[@]+"${children[@]}"}; do kill "$child" 2>/dev/null || true; done
  for child in ${children[@]+"${children[@]}"}; do wait "$child" 2>/dev/null || true; done
  children=()
}
cleanup() {
  stop_fixture
  if [[ ${RTSP_KEEP_LOGS:-0} == 1 ]]; then printf 'Smoke logs: %s\n' "$scratch"; else
    rm -rf "$scratch"
  fi
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
base_port=${RTSP_SMOKE_PORT:-28554}
c_port=$((base_port+1))
relay_port=$((base_port+2))

wait_for_port() {
  python3 - "$1" <<'PY'
import socket, sys, time
port = int(sys.argv[1])
for _ in range(50):
    try:
        with socket.create_connection(("127.0.0.1", port), 0.2):
            break
    except OSError:
        time.sleep(0.1)
else:
    raise SystemExit(f"RTSP fixture did not listen on {port}")
PY
}

python3 - "$base_port" "$c_port" "$relay_port" <<'PY'
import socket, sys
for port in map(int, sys.argv[1:]):
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", port))
PY

go test -c -o "$scratch/vlc.test" ./internal/vlc
test_stream() {
  local url=$1 video=$2 audio=$3
  shift 3
  env RTSP_TEST_URL="$url" RTSP_TEST_VIDEO="$video" RTSP_TEST_AUDIO="$audio" "$@" \
    "$scratch/vlc.test" -test.v -test.run '^TestLiveRTSP$'
}

# The checked-in C fixture uses a fixed port. Compile a scratch copy so
# the existing local service on 8554 can keep running.
sed "s/^#define PORT 8554/#define PORT $c_port/" ../rtsp_c/rtsp_h264_demo.c > "$scratch/c_fixture.c"
cc -O2 -D_DARWIN_C_SOURCE "$scratch/c_fixture.c" -o "$scratch/c_fixture"
ffmpeg -hide_banner -loglevel error -f lavfi -i 'testsrc2=size=640x360:rate=25' \
  -t 4 -c:v libx264 -preset ultrafast -tune zerolatency -x264-params aud=1 -g 25 -f h264 "$scratch/test.h264"
"$scratch/c_fixture" "$scratch/test.h264" >"$scratch/c_fixture.log" 2>&1 &
children+=("$!")
wait_for_port "$c_port"
test_stream "rtsp://127.0.0.1:$c_port/live" yes none
stop_fixture

mkdir "$scratch/relay"
cp ../rtsp_test/go.mod ../rtsp_test/go.sum "$scratch/relay/"
sed -e "s/\":8554\"/\"127.0.0.1:$relay_port\"/" \
  -e 's/":8000"/"127.0.0.1:28000"/' -e 's/":8001"/"127.0.0.1:28001"/' \
  ../rtsp_test/main.go > "$scratch/relay/main.go"
(cd "$scratch/relay" && env CGO_ENABLED=0 go build -o "$scratch/relay_fixture" .)
"$scratch/relay_fixture" >"$scratch/relay.log" 2>&1 &
children+=("$!")
wait_for_port "$relay_port"
url="rtsp://127.0.0.1:$relay_port/live/test"

push_and_test() {
  local audio_expect=$1
  shift
  ffmpeg -nostdin -hide_banner -loglevel error -re \
    -f lavfi -i 'testsrc2=size=1280x720:rate=25' -re -f lavfi -i 'sine=frequency=660:sample_rate=48000' \
    "$@" -rtsp_transport tcp -f rtsp "$url" >"$scratch/push.log" 2>&1 &
  local pid=$!
  children+=("$pid")
  for ((counter=0; counter<40; counter++)); do
    if ffprobe -v error -rtsp_transport tcp -show_entries stream=codec_name \
      -of csv=p=0 "$url" >"$scratch/codecs" 2>/dev/null; then break; fi
    if ! kill -0 "$pid" 2>/dev/null; then cat "$scratch/push.log"; return 1; fi
    sleep .25
  done
  test_stream "$url" "$audio_expect" yes
  if [[ $audio_expect == yes && "$*" == *libx264* ]]; then
    test_stream "$url" yes yes RTSP_TEST_TRANSPORT=udp
  fi
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  children=("${children[0]}")
}

push_and_test yes -c:v libx264 -preset ultrafast -tune zerolatency -g 25 -c:a aac
push_and_test yes -c:v libx265 -preset ultrafast -x265-params log-level=error:keyint=25 -c:a pcm_mulaw -ar 8000
push_and_test none -vn -c:a libopus
RTSP_TEST_RECONNECT="$url" go test -count=1 -run "^TestReconnect$" -v ./internal/player

stop_fixture
cat > "$scratch/mediamtx.yml" <<YAML
rtspAddress: 127.0.0.1:$base_port
rtspTransports: [tcp]
rtmp: no
hls: no
webrtc: no
srt: no
authInternalUsers:
  - user: rtsp-test
    pass: fixture-password
    ips: [127.0.0.1]
    permissions:
      - action: read
  - user: any
    ips: [127.0.0.1]
    permissions:
      - action: publish
paths:
  live:
YAML
mediamtx "$scratch/mediamtx.yml" >"$scratch/mediamtx.log" 2>&1 &
children+=("$!")
wait_for_port "$base_port"
url="rtsp://127.0.0.1:$base_port/live"
ffmpeg -nostdin -hide_banner -loglevel error -re -f lavfi -i 'testsrc2=size=640x360:rate=25' \
  -c:v libx264 -preset ultrafast -tune zerolatency -g 25 -an \
  -rtsp_transport tcp -f rtsp "$url" >"$scratch/auth-push.log" 2>&1 &
children+=("$!")
sleep 1
test_stream "$url" yes none RTSP_TEST_EXPECT_AUTH=1
test_stream "$url" yes none RTSP_TEST_USER=rtsp-test RTSP_TEST_PASSWORD=fixture-password
