#include "bridge.h"
#include <vlc/vlc.h>

#include <stdatomic.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#ifdef _WIN32
#define WIN32_LEAN_AND_MEAN
#include <windows.h>
#include <malloc.h>
typedef CRITICAL_SECTION mutex;
#define lock EnterCriticalSection
#define unlock LeaveCriticalSection
#define destroy_mutex DeleteCriticalSection
#define free_aligned _aligned_free
static void init_mutex(mutex *m) { InitializeCriticalSection(m); }
static void *alloc_aligned(size_t size) { return _aligned_malloc(size, 32); }
#else
#include <pthread.h>
typedef pthread_mutex_t mutex;
#define lock pthread_mutex_lock
#define unlock pthread_mutex_unlock
#define destroy_mutex pthread_mutex_destroy
#define free_aligned free
static void init_mutex(mutex *m) { pthread_mutex_init(m, NULL); }
static void *alloc_aligned(size_t size) { return aligned_alloc(32, size); }
#endif

extern void rtspVideoReady(uintptr_t handle);

typedef struct video_buffer {
    struct rtsp_vlc *owner;
    unsigned width, height, stride;
    unsigned char *writing, *ready;
} video_buffer;

struct rtsp_vlc {
    libvlc_instance_t *instance;
    libvlc_media_player_t *player;
    libvlc_media_t *media;
    uintptr_t handle;
    mutex frames;
    video_buffer *latest;
    uint64_t serial;
    atomic_bool auth;
};

static unsigned setup(void **opaque, char *chroma, unsigned *width, unsigned *height,
                      unsigned *pitch, unsigned *lines) {
    // Budget per source and protect the pitch calculation from invalid metadata.
    if (!*width || !*height || *width > 4096 || *height > 4096)
        return 0;

    video_buffer *buffer = calloc(1, sizeof(*buffer));
    if (!buffer)
        return 0;
    buffer->owner = *opaque;
    buffer->width = *width;
    buffer->height = *height;
    buffer->stride = (*width * 4 + 31) & ~31u;
    *pitch = buffer->stride;
    *lines = (*height + 31) & ~31u;
    size_t size = (size_t)*pitch * *lines;
    buffer->writing = alloc_aligned(size);
    buffer->ready = alloc_aligned(size);
    if (!buffer->ready || !buffer->writing) {
        free_aligned(buffer->writing);
        free_aligned(buffer->ready);
        free(buffer);
        return 0;
    }
    memcpy(chroma, "RV32", 4);
    *opaque = buffer;
    return 1;
}

static void cleanup(void *opaque) {
    video_buffer *buffer = opaque;
    rtsp_vlc *source = buffer->owner;
    lock(&source->frames);
    if (source->latest == buffer)
        source->latest = NULL;
    unlock(&source->frames);
    free_aligned(buffer->writing);
    free_aligned(buffer->ready);
    free(buffer);
}

static void *lock_picture(void *opaque, void **planes) {
    video_buffer *buffer = opaque;
    planes[0] = buffer->writing;
    planes[1] = planes[2] = NULL;
    return buffer;
}

static void display_picture(void *opaque, void *picture) {
    (void)picture;
    video_buffer *buffer = opaque;
    rtsp_vlc *source = buffer->owner;
    lock(&source->frames);
    // VLC 3 vmem calls Prepare and Display on the same vout thread.
    unsigned char *previous = buffer->ready;
    buffer->ready = buffer->writing;
    buffer->writing = previous;
    source->latest = buffer;
    ++source->serial;
    unlock(&source->frames);
    rtspVideoReady(source->handle);
}

static void on_log(void *opaque, int level, const libvlc_log_t *ctx,
                   const char *format, va_list args) {
    (void)level;
    (void)ctx;
    // Keep raw VLC messages private. They may contain the complete stream URL.
    char message[1024];
    vsnprintf(message, sizeof(message), format, args);
    if (strstr(message, "authentication failed") || strstr(message, "401 Unauthorized")) {
        rtsp_vlc *source = opaque;
        atomic_store(&source->auth, true);
    }
}

static bool add_credential(libvlc_media_t *media, const char *key, const char *value) {
    size_t size = strlen(key) + strlen(value) + 1;
    char *option = malloc(size);
    if (!option)
        return false;
    snprintf(option, size, "%s%s", key, value);
    libvlc_media_add_option_flag(media, option, libvlc_media_option_trusted);
    free(option);
    return true;
}

rtsp_vlc *rtsp_vlc_open(const char *url, const char *user, const char *password,
                        int tcp, int cache_ms, uintptr_t handle) {
    rtsp_vlc *source = calloc(1, sizeof(*source));
    if (!source)
        return NULL;
    init_mutex(&source->frames);
    atomic_init(&source->auth, false);
    source->handle = handle;
    const char *arguments[] = {
        "--ignore-config", "--no-interact", "--keystore=memory", "--no-video-title-show",
        "--no-plugins-cache", "--ipv4-timeout=5000", "--no-spu", "--verbose=0"
    };
    source->instance = libvlc_new(sizeof(arguments) / sizeof(arguments[0]), arguments);
    if (!source->instance)
        goto fail;
    libvlc_log_set(source->instance, on_log, source);
    source->media = libvlc_media_new_location(source->instance, url);
    if (!source->media)
        goto fail;
    libvlc_media_add_option(source->media, tcp ? ":rtsp-tcp" : ":no-rtsp-tcp");
    char cache[40];
    snprintf(cache, sizeof(cache), ":network-caching=%d", cache_ms);
    libvlc_media_add_option(source->media, cache);
    if (*user && (!add_credential(source->media, ":rtsp-user=", user) ||
                  !add_credential(source->media, ":rtsp-pwd=", password)))
        goto fail;
    source->player = libvlc_media_player_new_from_media(source->media);
    if (!source->player)
        goto fail;
    libvlc_video_set_callbacks(source->player, lock_picture, NULL, display_picture, source);
    libvlc_video_set_format_callbacks(source->player, setup, cleanup);
    return source;

fail:
    rtsp_vlc_close(source);
    return NULL;
}

int rtsp_vlc_play(rtsp_vlc *source) {
    return libvlc_media_player_play(source->player);
}

void rtsp_vlc_audio(rtsp_vlc *source, int volume, bool muted) {
    // Set mute first to avoid a momentary jump when restoring a muted session.
    if (muted)
        libvlc_audio_set_mute(source->player, true);
    libvlc_audio_set_volume(source->player, volume);
    if (!muted)
        libvlc_audio_set_mute(source->player, false);
}

static void fourcc(char out[5], uint32_t codec) {
    for (unsigned index = 0; index < 4; index++)
        out[index] = (char)(codec >> (8 * index));
    out[4] = '\0';
}

rtsp_vlc_stats rtsp_vlc_status(rtsp_vlc *source, bool read_tracks) {
    libvlc_state_t state = libvlc_media_player_get_state(source->player);
    rtsp_vlc_stats result = {0};
    result.ended = state == libvlc_Error || state == libvlc_Ended || state == libvlc_Stopped;
    result.auth = result.ended && atomic_load(&source->auth);
    libvlc_media_stats_t stats = {0};
    if (libvlc_media_get_stats(source->media, &stats)) {
        result.audio_frames = stats.i_decoded_audio;
        result.played_audio_buffers = stats.i_played_abuffers;
        result.received_bytes = (uint32_t)stats.i_demux_read_bytes;
    }
    lock(&source->frames);
    result.video_frames = (int)source->serial;
    unlock(&source->frames);
    if (!read_tracks)
        return result;

    libvlc_media_track_t **tracks = NULL;
    unsigned count = libvlc_media_tracks_get(source->media, &tracks);
    for (unsigned index = 0; index < count; index++) {
        libvlc_media_track_t *track = tracks[index];
        if (track->i_type == libvlc_track_audio && !result.audio_codec[0]) {
            fourcc(result.audio_codec, track->i_codec);
        } else if (track->i_type == libvlc_track_video && !result.video_codec[0]) {
            fourcc(result.video_codec, track->i_codec);
            if (track->video) {
                result.video_width = track->video->i_width;
                result.video_height = track->video->i_height;
                if (track->video->i_frame_rate_den)
                    result.fps = (double)track->video->i_frame_rate_num / track->video->i_frame_rate_den;
            }
        }
    }
    if (count)
        libvlc_media_tracks_release(tracks, count);
    return result;
}

bool rtsp_vlc_frame_info(rtsp_vlc *source, uint64_t *serial, unsigned *width, unsigned *height) {
    lock(&source->frames);
    video_buffer *buffer = source->latest;
    bool available = buffer && *serial != source->serial;
    if (available) {
        *serial = source->serial;
        *width = buffer->width;
        *height = buffer->height;
    }
    unlock(&source->frames);
    return available;
}

bool rtsp_vlc_copy(rtsp_vlc *source, uint64_t *serial, unsigned width, unsigned height, unsigned char *out) {
    lock(&source->frames);
    video_buffer *buffer = source->latest;
    bool available = buffer && buffer->width == width && buffer->height == height;
    if (available) {
        const size_t row_bytes = (size_t)width * 4;
        for (unsigned y = 0; y < height; y++)
            memcpy(out + y * row_bytes, buffer->ready + (size_t)y * buffer->stride, row_bytes);
        *serial = source->serial;
    }
    unlock(&source->frames);

    // RV32 leaves alpha undefined. Viva requires premultiplied BGRA.
    if (available) {
        for (size_t i = 3, size = (size_t)width * height * 4; i < size; i += 4)
            out[i] = 255;
    }
    return available;
}

void rtsp_vlc_close(rtsp_vlc *source) {
    if (source->player) {
        libvlc_media_player_stop(source->player);
        libvlc_media_player_release(source->player);
    }
    if (source->media)
        libvlc_media_release(source->media);
    if (source->instance) {
        libvlc_log_unset(source->instance);
        libvlc_release(source->instance);
    }
    destroy_mutex(&source->frames);
    free(source);
}

const char *rtsp_vlc_version(void) { return libvlc_get_version(); }
