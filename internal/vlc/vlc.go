// Package vlc connects libVLC's video memory output and audio output to the player.
package vlc

/*
#include <stdlib.h>
#include "bridge.h"
*/
import "C"

import (
	"errors"
	"runtime/cgo"
	"strings"
	"unsafe"
)

type Source struct {
	URL, Username, Password string
	TCP                     bool
	CacheMS                 int
}

type Stats struct {
	Ended, Auth                             bool
	AudioFrames, PlayedBuffers, VideoFrames int
	ReceivedBytes                           uint64
	VideoWidth, VideoHeight                 int
	VideoCodec, AudioCodec                  string
	FPS                                     float64
}

type Frame struct {
	Serial        uint64
	Width, Height int
	Pixels        []byte
}

type Session struct {
	native *C.rtsp_vlc
	handle cgo.Handle
}

func Version() string { return C.GoString(C.rtsp_vlc_version()) }

func Open(source Source, notify func()) (*Session, error) {
	if !strings.HasPrefix(Version(), "3.0.") {
		return nil, errors.New("播放器需要 libVLC 3.0")
	}

	url := C.CString(source.URL)
	user := C.CString(source.Username)
	password := C.CString(source.Password)
	defer C.free(unsafe.Pointer(url))
	defer C.free(unsafe.Pointer(user))
	defer C.free(unsafe.Pointer(password))

	handle := cgo.NewHandle(notify)
	tcp := C.int(0)
	if source.TCP {
		tcp = 1
	}
	native := C.rtsp_vlc_open(url, user, password, tcp, C.int(source.CacheMS), C.uintptr_t(handle))
	if native == nil {
		handle.Delete()
		return nil, errors.New("无法初始化 libVLC 播放引擎")
	}
	return &Session{native: native, handle: handle}, nil
}

//export rtspVideoReady
func rtspVideoReady(handle C.uintptr_t) {
	cgo.Handle(handle).Value().(func())()
}

func (s *Session) Play() bool { return C.rtsp_vlc_play(s.native) == 0 }

func (s *Session) SetAudio(volume int, mute bool) {
	C.rtsp_vlc_audio(s.native, C.int(volume), C.bool(mute))
}

func (s *Session) Stats(readTracks bool) Stats {
	value := C.rtsp_vlc_status(s.native, C.bool(readTracks))
	return Stats{
		Ended: value.ended != 0, Auth: value.auth != 0,
		AudioFrames: int(value.audio_frames), PlayedBuffers: int(value.played_audio_buffers),
		VideoFrames: int(value.video_frames), ReceivedBytes: uint64(value.received_bytes),
		VideoWidth: int(value.video_width), VideoHeight: int(value.video_height),
		VideoCodec: codecName(C.GoString(&value.video_codec[0])),
		AudioCodec: codecName(C.GoString(&value.audio_codec[0])), FPS: float64(value.fps),
	}
}

// Frame copies the latest picture into immutable Go memory. The caller holds
// the session alive until this method returns.
func (s *Session) Frame(previous uint64) Frame {
	serial := C.uint64_t(previous)
	var width, height C.uint
	if !bool(C.rtsp_vlc_frame_info(s.native, &serial, &width, &height)) {
		return Frame{}
	}
	pixels := make([]byte, int(width)*int(height)*4)
	if !bool(C.rtsp_vlc_copy(s.native, &serial, width, height, (*C.uchar)(&pixels[0]))) {
		return Frame{}
	}
	return Frame{Serial: uint64(serial), Width: int(width), Height: int(height), Pixels: pixels}
}

func (s *Session) Close() {
	C.rtsp_vlc_close(s.native)
	s.handle.Delete()
}

func codecName(codec string) string {
	switch value := strings.TrimSpace(strings.ToUpper(codec)); value {
	case "H264", "AVC1":
		return "H.264"
	case "HEVC", "H265", "HVC1":
		return "H.265"
	case "MP4A", "AAC":
		return "AAC"
	case "ULAW", "MULAW", "MLAW", "PCMU":
		return "G.711 μ-law"
	case "ALAW", "PCMA":
		return "G.711 A-law"
	case "OPUS":
		return "Opus"
	default:
		return value
	}
}
