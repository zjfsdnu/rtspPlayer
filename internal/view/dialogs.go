package view

import (
	"strconv"
	"strings"

	"github.com/vivaui/viva/ui"

	"rtspPlayer/internal/config"
)

func (m *Model) dialogs() {
	m.settingsDialog()
	m.historyDialog()
	m.clearDialog()
	m.authDialog()
}

func (m *Model) settingsDialog() {
	ui.Modal(&m.settingsOpen, "设置", ui.ModalSpec{Width: 420}, func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			ui.Switch(&m.draftAutoPlay, "启动时播放上次直播源")
			ui.Switch(&m.draftAutoReconnect, "断线后自动重连")
			ui.TextField(&m.cacheText, "网络缓存（毫秒）", "50–5000").FillWidth()
			if _, valid := cacheValue(m.cacheText); !valid {
				ui.Text("网络缓存应为 50–5000 毫秒").Muted()
			}
		})
	}, func() {
		value, valid := cacheValue(m.cacheText)
		if ui.Button("完成").Disabled(!valid).Clicked() {
			m.settings.CacheMS = value
			m.settings.AutoPlay, m.settings.AutoReconnect = m.draftAutoPlay, m.draftAutoReconnect
			m.settingsOpen = false
			m.save()
		}
	})
}

func cacheValue(raw string) (int, bool) {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	return value, err == nil && value >= 50 && value <= 5000
}

func (m *Model) historyDialog() {
	var selected config.Stream
	var deleteURL string
	ui.Modal(&m.historyOpen, "历史记录", ui.ModalSpec{Width: 590}, func() {
		if len(m.settings.History) == 0 {
			ui.Text("还没有成功播放的直播源").Muted()
			return
		}
		ui.Scroll().Height(270).FillWidth().Scrollbars().Children(func() {
			ui.Column().FillWidth().Gap(6).Children(func() {
				for _, saved := range m.settings.History {
					ui.Key(saved.URL)
					ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
						if ui.Button(saved.URL).Grow(1).Ellipsis().Clicked() {
							selected = saved
						}
						if ui.Button("删除").Clicked() {
							deleteURL = saved.URL
						}
					})
				}
			})
		})
	}, func() {
		if ui.Button("清空历史").Disabled(len(m.settings.History) == 0).Clicked() {
			m.historyOpen = false
			m.clearOpen = true
		}
		if ui.Button("关闭").Clicked() {
			m.historyOpen = false
		}
	})
	if deleteURL != "" {
		m.settings.Forget(deleteURL)
		m.save()
	}
	if selected.URL != "" {
		m.historyOpen = false
		m.playSaved(selected)
	}
}

func (m *Model) clearDialog() {
	ui.Modal(&m.clearOpen, "清空播放历史？", ui.ModalSpec{Width: 380}, func() {
		ui.Text("清空后，启动时将没有可恢复的地址。")
	}, func() {
		if ui.Button("取消").Clicked() {
			m.clearOpen = false
			m.historyOpen = true
		}
		if ui.Button("清空").Clicked() {
			m.settings.History = nil
			m.settings.LastURL = ""
			m.clearOpen = false
			m.save()
		}
	})
}

func (m *Model) authDialog() {
	var submitted bool
	ui.Modal(&m.authOpen, "RTSP 认证", ui.ModalSpec{Width: 430}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Text(m.pending.URL).FillWidth().Ellipsis().Muted()
			ui.TextField(&m.username, "用户名", "").FillWidth()
			submitted = ui.TextField(&m.password, "密码", "").FillWidth().Secure().Submitted()
		})
	}, func() {
		if ui.Button("取消").Clicked() {
			m.authOpen = false
		}
		if ui.Button("连接").Disabled(m.username == "").Clicked() || submitted && m.username != "" {
			m.pending.Username, m.pending.Password, m.pending.RequiresPassword = m.username, m.password, true
			m.play(m.pending)
			m.authOpen = false
		}
	})
	if !m.authOpen {
		m.pending = config.Input{}
		m.password = ""
	}
}
