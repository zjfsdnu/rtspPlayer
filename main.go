package main

import (
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui/desktop"

	"rtspPlayer/internal/config"
	"rtspPlayer/internal/view"
)

func init() { runtime.LockOSThread() }

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	useBundledPlugins()
	path, pathErr := config.Path()
	if override := os.Getenv("RTSP_PLAYER_CONFIG"); override != "" {
		path, pathErr = override, nil
	}
	settings := config.Defaults()
	var notice string
	if pathErr != nil {
		notice = "无法定位用户配置目录"
	} else if saved, err := config.Load(path); err != nil {
		notice = err.Error()
		if errors.Is(err, config.ErrCannotPreserve) {
			path = ""
		}
		settings = saved
	} else {
		settings = saved
	}
	model := view.New(path, settings, notice)
	defer model.Close()
	return app.RunApplication(func(application *app.Application) error {
		window, err := desktop.OpenWindow(application, model.WindowConfig(), model.PageConfig())
		if err != nil {
			return err
		}
		model.SetFullscreen = window.SetFullscreen
		model.Start()
		return nil
	})
}

func useBundledPlugins() {
	executable, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(executable)
	plugins := filepath.Join(dir, "plugins")
	if runtime.GOOS == "darwin" {
		plugins = filepath.Join(dir, "..", "Frameworks", "VLC", "plugins")
	}
	if info, err := os.Stat(plugins); err == nil && info.IsDir() {
		_ = os.Setenv("VLC_PLUGIN_PATH", plugins)
	}
}
