// Package player owns the lifecycle of a live RTSP connection.
package player

import (
	"context"
	"sync"
	"time"

	"rtspPlayer/internal/config"
	"rtspPlayer/internal/vlc"
)

type State int

const (
	Idle State = iota
	Connecting
	Playing
	Retrying
	AuthRequired
	Failed
)

type Snapshot struct {
	State   State
	Stream  config.Stream
	Stats   vlc.Stats
	Kbps    int
	RetryIn time.Duration
	Message string
	// Started increases once per successfully played user request, even
	// when the UI misses the brief initial Playing state.
	Started       uint64
	StartedStream config.Stream
}

type Options struct {
	TCP, Reconnect bool
	CacheMS        int
}

type audioSettings struct {
	volume int
	muted  bool
}

type Controller struct {
	notify func()

	mu           sync.Mutex
	generation   uint64
	attempt      uint64
	session      *vlc.Session
	snapshot     Snapshot
	audio        audioSettings
	audioChanged chan struct{}

	// Calls that change the intent are serialized by the UI thread.
	cancel context.CancelFunc
	done   <-chan struct{}
}

func New(notify func(), volume int, muted bool) *Controller {
	return &Controller{notify: notify, audio: audioSettings{volume, muted}, audioChanged: make(chan struct{}, 1)}
}

func (p *Controller) Play(input config.Input, options Options) {
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	previous := p.done
	done := make(chan struct{})
	p.cancel, p.done = cancel, done

	p.mu.Lock()
	p.generation++
	generation := p.generation
	p.session = nil
	p.snapshot.State = Connecting
	p.snapshot.Stream = input.Stream
	p.snapshot.Stats = vlc.Stats{}
	p.snapshot.Kbps = 0
	p.snapshot.Message = ""
	p.mu.Unlock()

	go func() {
		defer close(done)
		if previous != nil {
			<-previous
		}
		if ctx.Err() != nil {
			return
		}
		p.run(ctx, generation, input, options)
	}()
}

func (p *Controller) Stop() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.mu.Lock()
	p.generation++
	p.session = nil
	p.snapshot.State = Idle
	p.snapshot.Stats = vlc.Stats{}
	p.snapshot.Kbps = 0
	p.snapshot.Message = ""
	p.mu.Unlock()
}

func (p *Controller) Close() {
	p.Stop()
	if p.done != nil {
		<-p.done
	}
}

func (p *Controller) SetAudio(volume int, muted bool) {
	p.mu.Lock()
	p.audio = audioSettings{volume, muted}
	p.mu.Unlock()
	select {
	case p.audioChanged <- struct{}{}:
	default:
	}
}

func (p *Controller) Read(attempt, serial uint64) (Snapshot, uint64, vlc.Frame) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session == nil {
		return p.snapshot, 0, vlc.Frame{}
	}
	if attempt != p.attempt {
		serial = 0
	}
	return p.snapshot, p.attempt, p.session.Frame(serial)
}

func (p *Controller) update(generation uint64, update func(*Snapshot)) {
	p.mu.Lock()
	valid := p.generation == generation
	if valid {
		update(&p.snapshot)
	}
	p.mu.Unlock()
	if valid {
		p.notify()
	}
}

func (p *Controller) useSession(generation uint64, session *vlc.Session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.generation != generation {
		return false
	}
	p.attempt++
	p.session = session
	return true
}

func (p *Controller) release(session *vlc.Session) {
	p.mu.Lock()
	if p.session == session {
		p.session = nil
	}
	p.mu.Unlock()
	session.Close()
}

func (p *Controller) applyAudio(session *vlc.Session) {
	p.mu.Lock()
	settings := p.audio
	p.mu.Unlock()
	session.SetAudio(settings.volume, settings.muted)
}

var retryDelay = [...]time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 15 * time.Second}

func (p *Controller) run(ctx context.Context, generation uint64, input config.Input, options Options) {
	recorded := false
	failures := 0
	for ctx.Err() == nil {
		p.update(generation, func(state *Snapshot) {
			state.State, state.Message, state.Kbps = Connecting, "", 0
			state.Stats = vlc.Stats{}
		})
		session, err := vlc.Open(vlc.Source{
			URL: input.PlaybackURL, Username: input.Username, Password: input.Password, TCP: options.TCP, CacheMS: options.CacheMS,
		}, p.notify)
		if err != nil {
			p.update(generation, func(state *Snapshot) { state.State = Failed; state.Message = err.Error() })
			return
		}
		if !p.useSession(generation, session) {
			session.Close()
			return
		}
		p.applyAudio(session)
		var auth, played bool
		if session.Play() {
			auth, played = p.monitor(ctx, generation, session, input.Stream, &recorded)
		}
		p.release(session)
		if ctx.Err() != nil {
			return
		}
		if auth {
			p.update(generation, func(state *Snapshot) {
				state.State = AuthRequired
				state.Message = "需要有效的 RTSP 用户名和密码"
			})
			return
		}
		if !options.Reconnect {
			p.update(generation, func(state *Snapshot) { state.State = Failed; state.Message = "连接失败或直播源已断开" })
			return
		}
		if played {
			failures = 0
		}
		delay := retryDelay[min(failures, len(retryDelay)-1)]
		failures = min(failures+1, len(retryDelay)-1)
		p.update(generation, func(state *Snapshot) { state.State = Retrying; state.RetryIn = delay })
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (p *Controller) monitor(ctx context.Context, generation uint64, session *vlc.Session, stream config.Stream, recorded *bool) (auth, played bool) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	lastProgress, lastInfo := time.Now(), time.Now()
	var lastStats, trackInfo vlc.Stats
	var kbps int
	var previousBytes uint64

	for {
		select {
		case <-ctx.Done():
			return false, played
		case <-p.audioChanged:
			p.applyAudio(session)
		case now := <-ticker.C:
			readTracks := now.Sub(lastInfo) >= time.Second
			stats := session.Stats(readTracks)
			if stats.Ended {
				return stats.Auth, played
			}
			if stats.AudioFrames != lastStats.AudioFrames || stats.VideoFrames != lastStats.VideoFrames {
				lastProgress = now
				if !played || stats.PlayedBuffers > 0 && lastStats.PlayedBuffers == 0 {
					p.applyAudio(session)
				}
				played = true
			}
			if now.Sub(lastProgress) >= 12*time.Second {
				return false, played
			}

			if readTracks {
				if stats.ReceivedBytes >= previousBytes {
					kbps = int(float64(stats.ReceivedBytes-previousBytes) * 8 / now.Sub(lastInfo).Seconds() / 1000)
				}
				previousBytes, lastInfo, trackInfo = stats.ReceivedBytes, now, stats
			}
			if played && (!*recorded || readTracks) {
				p.update(generation, func(state *Snapshot) {
					state.State, state.Stats, state.Kbps = Playing, trackInfo, kbps
					state.Stats.AudioFrames, state.Stats.VideoFrames = stats.AudioFrames, stats.VideoFrames
					if !*recorded {
						state.Started++
						state.StartedStream = stream
					}
				})
				*recorded = true
			} else if played && lastStats.VideoFrames == 0 && lastStats.AudioFrames == 0 {
				p.update(generation, func(state *Snapshot) { state.State = Playing })
			}
			lastStats = stats
		}
	}
}
