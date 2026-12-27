package ffmpeg

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"time"
)

// ErrBusy means as many files are played as may be at once.
var ErrBusy = errors.New("too many files are converted at once")

const (
	// mostPlays is how many files are converted at once: each takes a core.
	mostPlays = 2
	// playWait is how long a play waits for a slot: one that was just broken
	// off, e.g. by skipping, needs a moment to end.
	playWait = time.Second
	// playRate is the bit rate of what is played.
	playRate = "192k"
)

// Player turns files into MP3 while they are listened to.
type Player struct {
	program string
	slots   chan struct{}
	ctx     context.Context // ended by Stop
	stop    context.CancelFunc
}

// NewPlayer returns what plays with the program of c.
func NewPlayer(c *Client) *Player {
	ctx, stop := context.WithCancel(context.Background())
	return &Player{program: c.program, slots: make(chan struct{}, mostPlays), ctx: ctx, stop: stop}
}

// Free is ErrBusy while no further file can be played.
func (p *Player) Free() error {
	if len(p.slots) == cap(p.slots) {
		return ErrBusy
	}
	return nil
}

// Play writes the sound of a file from "from" on as MP3 to out. It ends ffmpeg
// as soon as ctx ends, out fails or Stop is called. Nothing is written when it
// returns ErrBusy.
func (p *Player) Play(ctx context.Context, file string, from time.Duration, out io.Writer) error {
	if err := p.take(ctx); err != nil {
		return err
	}
	defer func() { <-p.slots }()

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(p.ctx, cancel)()

	// "file:" and the whitelist as in Measure.
	cmd := exec.CommandContext(ctx, p.program, "-nostdin", "-v", "error", "-protocol_whitelist", "file,pipe",
		"-ss", strconv.FormatFloat(from.Seconds(), 'f', 3, 64), "-i", "file:"+file,
		"-map", "0:a:0", "-map_metadata", "-1", "-c:a", "libmp3lame", "-b:a", playRate, "-ac", strconv.Itoa(mostChannels),
		"-f", "mp3", "pipe:1")
	cmd.Stdout = out
	log, err := run(ctx, cmd)
	if err != nil && ctx.Err() == nil {
		return errors.Join(err, errors.New(log))
	}
	return ctx.Err()
}

// take waits a moment for a slot.
func (p *Player) take(ctx context.Context) error {
	timer := time.NewTimer(playWait)
	defer timer.Stop()
	select {
	case p.slots <- struct{}{}:
		return nil
	case <-timer.C:
		return ErrBusy
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop ends all that is played now and whatever is asked for later, and waits
// until each ffmpeg has ended.
func (p *Player) Stop() {
	p.stop()
	for range cap(p.slots) {
		p.slots <- struct{}{}
	}
}
