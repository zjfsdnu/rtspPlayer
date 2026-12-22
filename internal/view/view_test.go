package view

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"rtspPlayer/internal/config"
)

func TestDesktopLayoutAndHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	settings := config.Defaults()
	settings.Record(config.Stream{URL: "rtsp://camera.local/live", Username: "operator", RequiresPassword: true})
	model := New(path, settings, "")
	t.Cleanup(model.Close)
	windowConfig := model.WindowConfig()
	windowConfig.Width, windowConfig.Height = 680, 440
	page := ui.NewPage(model.PageConfig())
	session, err := headless.Open(desktop.Configure(page, windowConfig), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	for _, expectation := range [][]string{{"layout", "clean"}, {"named"}, {"text", "待播放"}} {
		if err := session.Expect(expectation...); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.ClickLabel("静音"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("历史记录"); err != nil {
		t.Fatal(err)
	}
	if err := session.ClickLabel("rtsp://camera.local/live"); err != nil {
		t.Fatal(err)
	}
	if err := session.Expect("text", "RTSP 认证"); err != nil {
		t.Fatal(err)
	}
	if model.username != "operator" || model.password != "" {
		t.Fatal("authentication fields were not restored correctly")
	}
	saved, err := config.Load(path)
	if err != nil || !saved.Muted {
		t.Fatalf("mute was not saved: %+v %v", saved, err)
	}
}

func TestFullscreenIsDeferredOutsideThePaint(t *testing.T) {
	model := New("", config.Defaults(), "")
	t.Cleanup(model.Close)
	page := ui.NewPage(model.PageConfig())
	session, err := headless.Open(desktop.Configure(page, model.WindowConfig()), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	requests := 0
	model.SetFullscreen = func(value bool) error {
		requests++
		model.fullscreen = value
		return nil
	}
	if err := session.ClickLabel("全屏"); err != nil {
		t.Fatal(err)
	}
	if requests != 0 {
		t.Fatal("native fullscreen called during a UI click")
	}
	if err := session.Driver().Pump(); err != nil {
		t.Fatal(err)
	}
	if requests != 1 || !model.fullscreen {
		t.Fatalf("fullscreen requests=%d state=%t", requests, model.fullscreen)
	}
}
