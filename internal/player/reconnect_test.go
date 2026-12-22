package player

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"rtspPlayer/internal/config"
)

func TestReconnect(t *testing.T) {
	address := os.Getenv("RTSP_TEST_RECONNECT")
	if address == "" {
		t.Skip("set RTSP_TEST_RECONNECT to the idle local test relay")
	}
	input, err := config.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	controller := New(func() {}, 10, true)
	t.Cleanup(controller.Close)
	controller.Play(input, Options{TCP: true, Reconnect: true, CacheMS: 300})
	waitState(t, controller, Retrying)

	startPublisher := func() func() {
		publisher := exec.Command("ffmpeg", "-nostdin", "-hide_banner", "-loglevel", "error", "-re",
			"-f", "lavfi", "-i", "testsrc2=size=320x240:rate=25", "-c:v", "libx264",
			"-tune", "zerolatency", "-preset", "ultrafast", "-g", "25", "-an",
			"-rtsp_transport", "tcp", "-f", "rtsp", address)
		if err := publisher.Start(); err != nil {
			t.Fatal(err)
		}
		stopped := false
		stop := func() {
			if !stopped {
				stopped = true
				_ = publisher.Process.Kill()
				_ = publisher.Wait()
			}
		}
		t.Cleanup(stop)
		return stop
	}

	stop := startPublisher()
	first := waitState(t, controller, Playing)
	stop()
	waitState(t, controller, Retrying)
	startPublisher()
	second := waitState(t, controller, Playing)
	if first.Started != 1 || second.Started != first.Started {
		t.Fatalf("an automatic reconnect changed the saved request: %d -> %d", first.Started, second.Started)
	}
	controller.Stop()
	waitState(t, controller, Idle)
}

func waitState(t *testing.T, controller *Controller, expected State) Snapshot {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	var snapshot Snapshot
	for time.Now().Before(deadline) {
		snapshot, _, _ = controller.Read(0, 0)
		if snapshot.State == expected {
			return snapshot
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("state %v did not reach %v", snapshot.State, expected)
	return Snapshot{}
}
