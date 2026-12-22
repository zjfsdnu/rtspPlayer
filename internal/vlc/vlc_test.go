package vlc

import (
	"os"
	"strconv"
	"testing"
	"time"
)

func TestLiveRTSP(t *testing.T) {
	address := os.Getenv("RTSP_TEST_URL")
	if address == "" {
		t.Skip("set RTSP_TEST_URL to test a live stream")
	}
	needVideo := os.Getenv("RTSP_TEST_VIDEO") != "none"
	needAudio := os.Getenv("RTSP_TEST_AUDIO") != "none"
	duration, _ := strconv.Atoi(os.Getenv("RTSP_TEST_SECONDS"))
	expectAuth := os.Getenv("RTSP_TEST_EXPECT_AUTH") == "1"
	session, err := Open(Source{
		URL: address, Username: os.Getenv("RTSP_TEST_USER"), Password: os.Getenv("RTSP_TEST_PASSWORD"),
		TCP: os.Getenv("RTSP_TEST_TRANSPORT") != "udp", CacheMS: 300,
	}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	session.SetAudio(25, true)
	if !session.Play() {
		t.Fatal("libVLC rejected the playback request")
	}

	started := time.Now()
	deadline := started.Add(15 * time.Second)
	var previous uint64
	var began time.Time
	var width, height int
	lastProgress := started
	var previousAudio int
	for time.Now().Before(deadline) {
		stats := session.Stats(true)
		if stats.Ended {
			if expectAuth && stats.Auth {
				return
			}
			t.Fatalf("stream ended early: %+v", stats)
		}
		if needVideo {
			frame := session.Frame(previous)
			if frame.Serial != 0 {
				lastProgress = time.Now()
				previous = frame.Serial
				width, height = frame.Width, frame.Height
				if len(frame.Pixels) != width*height*4 || frame.Pixels[3] != 255 {
					t.Fatal("frame is not opaque BGRA")
				}
			}
		}
		if !needVideo && stats.PlayedBuffers != previousAudio {
			lastProgress = time.Now()
			previousAudio = stats.PlayedBuffers
		}
		if !began.IsZero() && time.Since(lastProgress) > 8*time.Second {
			t.Fatalf("playback stalled: %+v", stats)
		}
		videoReady := !needVideo || previous > 1
		audioReady := !needAudio || stats.PlayedBuffers > 0
		if !expectAuth && videoReady && audioReady {
			if began.IsZero() {
				began = time.Now()
				t.Logf("first media in %s, video %dx%d", began.Sub(started).Round(time.Millisecond), width, height)
				deadline = began.Add(time.Duration(duration)*time.Second + time.Second)
			}
			if time.Since(began) >= time.Duration(duration)*time.Second {
				t.Logf("after %s: %+v", time.Since(began).Round(time.Millisecond), stats)
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for live playback: %+v", session.Stats(true))
}
