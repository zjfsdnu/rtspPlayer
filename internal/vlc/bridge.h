#ifndef RTSPPLAYER_VLC_BRIDGE_H
#define RTSPPLAYER_VLC_BRIDGE_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

typedef struct rtsp_vlc rtsp_vlc;

typedef struct {
    int ended, auth, audio_frames, played_audio_buffers, video_frames;
    uint64_t received_bytes;
    char video_codec[5], audio_codec[5];
    unsigned video_width, video_height;
    double fps;
} rtsp_vlc_stats;

rtsp_vlc *rtsp_vlc_open(const char *url, const char *user, const char *password,
                        int tcp, int cache_ms, uintptr_t handle);
int rtsp_vlc_play(rtsp_vlc *);
void rtsp_vlc_audio(rtsp_vlc *, int volume, bool muted);
rtsp_vlc_stats rtsp_vlc_status(rtsp_vlc *, bool read_tracks);
bool rtsp_vlc_frame_info(rtsp_vlc *, uint64_t *serial, unsigned *width, unsigned *height);
bool rtsp_vlc_copy(rtsp_vlc *, uint64_t *serial, unsigned width, unsigned height, unsigned char *out);
void rtsp_vlc_close(rtsp_vlc *);
const char *rtsp_vlc_version(void);

#endif
