// Package view declares the Viva window and translates input into player actions.
package view

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/image"

	"rtspPlayer/internal/config"
	"rtspPlayer/internal/player"
)

type Model struct {
	settings      config.Settings
	path          string
	connection    *player.Controller
	invalidator   app.Invalidator
	SetFullscreen func(bool) error

	address                                                    string
	picture                                                    *image.State
	bitmap                                                     gfx.Bitmap
	attempt, serial, started                                   uint64
	snapshot                                                   player.Snapshot
	active                                                     config.Input
	volume                                                     ui.SliderState
	dirty                                                      bool
	message, configMessage                                     string
	fullscreen, settingsOpen, historyOpen, authOpen, clearOpen bool
	pending                                                    config.Input
	fullscreenPending                                          bool
	draftAutoPlay, draftAutoReconnect                          bool
	username, password, cacheText                              string
	theme                                                      ui.Theme
}

func New(path string, settings config.Settings, warning string) *Model {
	m := &Model{
		path: path, settings: settings, configMessage: warning, picture: image.New(),
		volume: ui.SliderState{Value: float32(settings.Volume)}, theme: ui.DarkTheme(),
	}
	m.connection = player.New(m.invalidator.Invalidate, settings.Volume, settings.Muted)
	m.picture.Pointer = func(event gfx.PointerEvent) gfx.EventResult {
		if event.Kind == gfx.PointerUp && event.Button == gfx.PointerButtonPrimary && event.DoubleClick() {
			m.toggleFullscreen()
			return gfx.EventResult{Handled: true}
		}
		return gfx.EventResult{}
	}
	if saved, ok := settings.LastStream(); ok {
		m.address = saved.URL
	}
	return m
}

func (m *Model) PageConfig() ui.PageConfig {
	return ui.PageConfig{View: m.page, Theme: &m.theme, EllipsisTooltips: true}
}

func (m *Model) WindowConfig() app.Config {
	return app.Config{
		Title: "RTSP Player", Class: "RTSPPlayer", Width: 1000, Height: 660, MinWidth: 680, MinHeight: 440,
		Invalidator: &m.invalidator, OnWake: m.onWake, OnFullscreen: func(value bool) { m.fullscreen = value },
	}
}

func (m *Model) Start() {
	if saved, ok := m.settings.LastStream(); ok && m.settings.AutoPlay {
		m.playSaved(saved)
		m.invalidator.Invalidate()
	}
}

func (m *Model) Close() {
	m.connection.Close()
	if m.dirty {
		m.save()
	}
}

func (m *Model) onWake() {
	// The native resize can trigger a synchronous repaint. Run it before
	// Viva begins laying out the next page.
	if m.fullscreenPending {
		m.fullscreenPending = false
		if err := m.SetFullscreen(!m.fullscreen); err != nil {
			m.message = "当前窗口无法进入或退出全屏"
		}
	}
	m.wake()
}

func (m *Model) wake() {
	snapshot, attempt, frame := m.connection.Read(m.attempt, m.serial)
	if attempt != m.attempt {
		m.attempt, m.serial, m.bitmap = attempt, 0, gfx.Bitmap{}
	}
	if frame.Serial != 0 {
		m.serial = frame.Serial
		width, height := frame.Width, frame.Height
		// VLC's RV32 surface can include padding up to the coded dimensions.
		if visible := snapshot.Stats.VideoWidth; visible > 0 && width >= visible && width-visible < 32 {
			width = visible
		}
		if visible := snapshot.Stats.VideoHeight; visible > 0 && height >= visible && height-visible < 32 {
			height = visible
		}
		m.bitmap = gfx.Bitmap{ID: attempt, Version: m.bitmap.Version + 1, Width: width, Height: height, Stride: frame.Width * 4, Pix: frame.Pixels}
	}
	if snapshot.Started != m.started {
		m.started = snapshot.Started
		m.settings.Record(snapshot.StartedStream)
		m.save()
	}
	if snapshot.State == player.AuthRequired && m.snapshot.State != player.AuthRequired {
		m.askCredentials(m.active)
		m.password = ""
		m.active.Password = ""
	}
	m.snapshot = snapshot
}

func (m *Model) playAddress(retry bool) {
	if retry && m.active.PlaybackURL != "" && m.active.URL == m.address && m.snapshot.State != player.AuthRequired {
		m.play(m.active)
		return
	}
	input, err := config.Parse(m.address)
	if err != nil {
		m.message = err.Error()
		return
	}
	if input.PlaybackURL == input.URL && input.Username == "" {
		for _, saved := range m.settings.History {
			if saved.URL == input.URL {
				m.playSaved(saved)
				return
			}
		}
	}
	if input.RequiresPassword && input.Password == "" {
		m.address = input.URL
		m.askCredentials(input)
		return
	}
	m.play(input)
}

func (m *Model) playSaved(saved config.Stream) {
	m.address = saved.URL
	if saved.RequiresFullURL {
		m.message = "此来源需要完整地址，请重新粘贴后播放"
		return
	}
	input := config.Input{Stream: saved, PlaybackURL: saved.URL}
	if saved.RequiresPassword {
		m.askCredentials(input)
		return
	}
	m.play(input)
}

func (m *Model) askCredentials(input config.Input) {
	m.pending = input
	m.username, m.password = input.Username, ""
	m.authOpen = true
}

func (m *Model) play(input config.Input) {
	m.address = input.URL
	m.message = ""
	m.active = input
	m.connection.Play(input, player.Options{
		TCP: m.settings.Transport == "tcp", Reconnect: m.settings.AutoReconnect, CacheMS: m.settings.CacheMS,
	})
	m.wake()
}

func (m *Model) stop() {
	m.active = config.Input{}
	m.connection.Stop()
	m.message = ""
	m.wake()
}

func (m *Model) save() {
	m.dirty = true
	if m.path == "" {
		return
	}
	if err := config.Save(m.path, m.settings); err != nil {
		m.configMessage = "无法保存播放设置"
		return
	}
	m.configMessage = ""
	m.dirty = false
}

func (m *Model) setAudio(volume int, muted bool) {
	m.settings.Volume, m.settings.Muted = volume, muted
	m.dirty = true
	m.connection.SetAudio(volume, muted)
	if !m.volume.Dragging() {
		m.save()
	}
}

func (m *Model) toggleFullscreen() {
	if m.SetFullscreen != nil {
		m.fullscreenPending = true
		m.invalidator.Invalidate()
	}
}

func (m *Model) page() {
	ui.Column().Fill().Pad(16).Gap(10).Children(func() {
		if !m.fullscreen {
			m.toolbar()
		}
		m.viewport()
		m.controls()
		m.status()
	})
	m.dialogs()
	if !m.authOpen && !m.settingsOpen && !m.historyOpen && !m.clearOpen {
		if ui.Shortcut(0, "m") {
			m.setAudio(m.settings.Volume, !m.settings.Muted)
		}
		if ui.Shortcut(0, "f") || (m.fullscreen && ui.Shortcut(0, "escape")) {
			m.toggleFullscreen()
		}
	}
}

func (m *Model) toolbar() {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		address := ui.TextField(&m.address, "RTSP 地址", "rtsp://").Grow(1)
		previousTransport := m.settings.Transport
		ui.Select(&m.settings.Transport, transports, transportLabel).Width(84).Label("传输协议")
		if m.settings.Transport != previousTransport {
			m.save()
		}
		if ui.Button("播放").Clicked() || address.Submitted() {
			m.playAddress(false)
		}
		if ui.Button("设置").Clicked() {
			m.cacheText = strconv.Itoa(m.settings.CacheMS)
			m.draftAutoPlay, m.draftAutoReconnect = m.settings.AutoPlay, m.settings.AutoReconnect
			m.settingsOpen = true
		}
	})
}

var transports = []string{"tcp", "udp"}

func transportLabel(value string) string { return strings.ToUpper(value) }

func (m *Model) viewport() {
	ui.Stack().Grow(1).FillWidth().Background(ui.RGB(8, 10, 14)).Children(func() {
		image.View("视频画面", m.picture.Reset().Bitmap(m.bitmap).Fit()).Fill()
		if m.bitmap.Width == 0 {
			ui.Column().Fill().Center().Gap(6).Children(func() {
				ui.Text(m.stateText()).FontSize(21).Bold()
				if m.snapshot.State == player.Idle {
					ui.Text("输入 RTSP 地址开始播放").Muted()
				}
			})
		}
	})
}

func (m *Model) controls() {
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		if ui.Button("停止").Disabled(m.snapshot.State == player.Idle).Clicked() {
			m.stop()
		}
		if ui.Button("重连").Disabled(strings.TrimSpace(m.address) == "").Clicked() {
			m.playAddress(true)
		}
		muteLabel := "静音"
		if m.settings.Muted {
			muteLabel = "取消静音"
		}
		if ui.Button(muteLabel).Clicked() {
			m.setAudio(m.settings.Volume, !m.settings.Muted)
		}
		ui.Slider(&m.volume).Range(0, 100).Step(1).Label("音量").Grow(1)
		if volume := int(m.volume.Value); volume != m.settings.Volume {
			m.setAudio(volume, m.settings.Muted)
		}
		if m.dirty && !m.volume.Dragging() && m.configMessage == "" {
			m.save()
		}
		ui.Textf("%d%%", m.settings.Volume).Width(42)
		if ui.Button("历史记录").Clicked() {
			m.historyOpen = true
		}
		fullscreenLabel := "全屏"
		if m.fullscreen {
			fullscreenLabel = "退出全屏"
		}
		if ui.Button(fullscreenLabel).Clicked() {
			m.toggleFullscreen()
		}
	})
}

func (m *Model) stateText() string {
	switch m.snapshot.State {
	case player.Connecting:
		return "正在连接"
	case player.Playing:
		if m.bitmap.Width == 0 {
			return "正在播放音频"
		}
		return "播放中"
	case player.Retrying:
		return fmt.Sprintf("%g 秒后重连", m.snapshot.RetryIn.Seconds())
	case player.AuthRequired, player.Failed:
		return m.snapshot.Message
	default:
		return "待播放"
	}
}

func (m *Model) status() {
	ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
		status := m.stateText()
		if m.message != "" {
			status = m.message
		}
		ui.Text(status).Grow(1).Ellipsis().Muted()
		stats := m.snapshot.Stats
		if m.bitmap.Width > 0 {
			ui.Textf("%d × %d", m.bitmap.Width, m.bitmap.Height).Muted()
		}
		if stats.FPS > 0 {
			ui.Textf("%g FPS", stats.FPS).Muted()
		}
		if stats.VideoCodec != "" {
			ui.Text(stats.VideoCodec).Muted()
		}
		if stats.AudioCodec != "" {
			label := stats.AudioCodec
			if stats.AudioFrames == 0 {
				label += " · 无音频帧"
			}
			ui.Text(label).Muted()
		}
		if m.snapshot.Kbps > 0 {
			ui.Textf("%.2f Mbps", float64(m.snapshot.Kbps)/1000).Muted()
		}
	})
	if m.configMessage != "" {
		ui.Text(m.configMessage).FillWidth().Ellipsis().Muted()
	}
}
