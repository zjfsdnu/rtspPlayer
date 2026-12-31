# RTSP Player

Viva v0.7.3 桌面播放器。输入 RTSP 地址并按回车或点击播放，视频在窗口中等比显示。默认使用 TCP。连接异常时可重连或停止。设置中的缓存和传输协议在下一次连接时应用。

![RTSP Player 播放 1080p 直播的界面](docs/images/rtsp-player-live.png)

## 安装和使用

| 平台 | 入口 |
| --- | --- |
| macOS Apple Silicon | 打开 `RTSPPlayer-macos-arm64.dmg`，将 `RTSPPlayer.app` 拖到 Applications。 |
| Windows x64 | 解压整个 `RTSPPlayer-windows-amd64.zip`，双击 `RTSPPlayer.exe`。 |
| Linux x64 | 解压 `RTSPPlayer-linux-amd64.tar.gz`，在 X11 或 XWayland 桌面运行 `./RTSPPlayer`。Linux 构建基线为 Debian 12，以及系统的 XCB、Pango 和 Cairo 库。 |

安装包内含 libVLC 和插件。请把程序与随包库一起移动。macOS 的本地测试包使用临时签名。首次连接局域网地址时，按系统提示允许本地网络访问。使用 Apple 签发的签名证书进行打包时，设置 `RTSP_MAC_SIGN_IDENTITY`。

- `M` 切换静音，`F` 或双击画面切换全屏，`Esc` 退出全屏。
- 应用保存上一次成功的地址、音量和静音。启动自动连接，带认证的地址先提示输入密码。
- 认证密码和未知查询参数保留在当前会话。含签名或其他被省略参数的历史地址需要重新粘贴完整网址。
- 历史最多保留 50 个成功的直播源，可单条删除或清空。
- 配置文件在系统的用户配置目录下的 `RTSPPlayer/config.json`。macOS 使用 `~/Library/Application Support`，Windows 使用 `%AppData%`，Linux 默认使用 `~/.config`，或由 `XDG_CONFIG_HOME` 指定。

## 开发和交付

使用 Go 1.27.5 和 CGO。Viva 库和 CLI 都由 `go.mod` 固定。macOS 需要 Xcode Command Line Tools，且默认使用本机 `/Applications/VLC.app` 中 libVLC 3.0.24 的 SDK。Windows 使用已解压的 [VideoLAN 3.0.24 Windows x64 压缩包](https://download.videolan.org/pub/videolan/vlc/3.0.24/win64/) 和 MinGW 兼容 C 编译器。Linux 也可通过下面的脚本准备带 Live555 的 3.0.24 SDK。

```sh
bash scripts/check.sh
bash scripts/smoke.sh

export VLC_SOURCE_ARCHIVE=/path/to/vlc-3.0.24.tar.xz
bash scripts/package.sh darwin

export VLC_SDK=/path/to/extracted/vlc-3.0.24
export CC=x86_64-w64-mingw32-gcc
bash scripts/package.sh windows
```

`smoke.sh` 依赖 FFmpeg、Python 3、MediaMTX 和同级 `rtsp_c`、`rtsp_test` 项目，在独立的回环端口启动测试源。

在干净的 Debian 12 x64 构建环境中准备 Linux SDK 和交付包。

```sh
sudo apt-get install build-essential pkg-config curl ca-certificates patch \
  libtool-bin gettext autopoint flex bison cmake nasm \
  libavcodec-dev libavformat-dev libavutil-dev libswscale-dev \
  libswresample-dev libpulse-dev libasound2-dev libgcrypt20-dev \
  libssl-dev libjpeg-dev libxcb1 libpango-1.0-0 libcairo2
export VLC_SOURCE_ARCHIVE=/path/to/vlc-3.0.24.tar.xz
bash scripts/linux-sdk.sh /path/to/empty/vlc-sdk
export VLC_SDK=/path/to/empty/vlc-sdk
bash scripts/check.sh
bash scripts/package.sh linux
```

从 [VideoLAN 3.0.24 发布目录](https://download.videolan.org/pub/videolan/vlc/3.0.24/) 获取源码包。交付物默认写到 `dist/`，包含构建信息、许可证及 `SHA256SUMS`。使用 `shasum -a 256 -c SHA256SUMS` 验证包。
