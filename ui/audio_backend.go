package ui

import (
	"os"
	"time"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/aac"
	_ "github.com/egoist/mygo/audio/flac"
	_ "github.com/egoist/mygo/audio/mp3"
	_ "github.com/egoist/mygo/audio/mp4"
	_ "github.com/egoist/mygo/audio/vorbis"
)

// audioPlayer is the small playback surface the native media cards and the
// read-aloud controller need; tests substitute a deterministic fake.
type audioPlayer interface {
	Play()
	Pause()
	Seek(time.Duration)
	Position() time.Duration
	Duration() time.Duration
	Playing() bool
	Close() error
}

// audioBackend opens a decoded audio stream from a session temporary file.
type audioBackend interface {
	Open(path, mediaType string) (audioPlayer, error)
}

type realAudioBackend struct{}

func (realAudioBackend) Open(path, mediaType string) (audioPlayer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	player, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return &mygoAudioPlayer{player: player}, nil
}

type mygoAudioPlayer struct {
	player *audio.Player
	closed bool
}

func (p *mygoAudioPlayer) Play() {
	if !p.closed {
		p.player.Play()
	}
}

func (p *mygoAudioPlayer) Pause() {
	if !p.closed {
		p.player.Pause()
	}
}

func (p *mygoAudioPlayer) Seek(d time.Duration) {
	if !p.closed {
		if d < 0 {
			d = 0
		}
		p.player.Seek(d)
	}
}

func (p *mygoAudioPlayer) Position() time.Duration {
	if p.closed {
		return 0
	}
	return p.player.Position()
}

func (p *mygoAudioPlayer) Duration() time.Duration {
	if p.closed {
		return 0
	}
	return p.player.Duration()
}

func (p *mygoAudioPlayer) Playing() bool {
	return !p.closed && p.player.Playing()
}

func (p *mygoAudioPlayer) Close() error {
	if p.closed {
		return nil
	}
	p.closed = true
	p.player.Close()
	return nil
}
