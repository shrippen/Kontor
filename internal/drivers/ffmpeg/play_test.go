package ffmpeg

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/program"
)

// endless is a player whose program writes its pid and never ends by itself.
func endless(t *testing.T) (*Player, string) {
	t.Helper()
	pids := filepath.Join(t.TempDir(), "pids")
	return NewPlayer(fake(t, "echo $$ >> "+pids+"; printf x; exec sleep 60")), pids
}

// heard tells when the first sound arrived.
type heard struct{ first chan struct{} }

func (s heard) Write(p []byte) (int, error) {
	select {
	case s.first <- struct{}{}:
	default:
	}
	return len(p), nil
}

// start plays in the background and waits until ffmpeg runs.
func start(t *testing.T, p *Player, ctx context.Context) <-chan error {
	t.Helper()
	out, done := heard{make(chan struct{}, 1)}, make(chan error, 1)
	go func() { done <- p.Play(ctx, "/x.wma", 0, out) }()
	select {
	case <-out.first:
	case err := <-done:
		t.Fatal(err)
	case <-time.After(10 * time.Second):
		t.Fatal("no sound")
	}
	return done
}

// gone fails the test if a process of the file still runs.
func gone(t *testing.T, pids string) {
	t.Helper()
	data, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.FieldsSeq(string(data)) {
		pid, err := strconv.Atoi(line)
		if err != nil {
			t.Fatal(err)
		}
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("ffmpeg %d still runs: %v", pid, err)
		}
	}
}

func TestPlayTwoAtOnce(t *testing.T) {
	p, pids := endless(t)
	ctx, cancel := context.WithCancel(context.Background())
	first, second := start(t, p, ctx), start(t, p, ctx)

	if err := p.Free(); !errors.Is(err, ErrBusy) {
		t.Errorf("free: %v", err)
	}
	if err := p.Play(context.Background(), "/x.wma", 0, io.Discard); !errors.Is(err, ErrBusy) {
		t.Errorf("third: %v", err)
	}

	// Breaking off ends ffmpeg and frees the slot.
	cancel()
	for _, done := range []<-chan error{first, second} {
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("broken off: %v", err)
		}
	}
	gone(t, pids)
	if err := p.Free(); err != nil {
		t.Error(err)
	}
}

// failing is a browser that has gone.
type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("gone") }

func TestPlayOutputGone(t *testing.T) {
	p, pids := endless(t)
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	go func() { done <- p.Play(ctx, "/x.wma", 0, failing{}) }()
	<-done
	gone(t, pids)
}

func TestPlayStop(t *testing.T) {
	p, pids := endless(t)
	done := start(t, p, context.Background())
	p.Stop()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still playing")
	}
	gone(t, pids)
	// Nothing starts after it.
	if err := p.Play(context.Background(), "/x.wma", 0, io.Discard); !errors.Is(err, ErrBusy) {
		t.Errorf("after stop: %v", err)
	}
}

// pausing is a browser that stops reading for a while, then goes on.
type pausing struct {
	got    int
	paused bool
}

func (p *pausing) Write(data []byte) (int, error) {
	if !p.paused {
		p.paused = true
		time.Sleep(pause)
	}
	p.got += len(data)
	return len(data), nil
}

// pause is longer than a killed ffmpeg may hold its output open.
const pause = 2 * program.StopWait

// Whoever pauses loses none of the sound, though ffmpeg has ended meanwhile.
func TestPlayPausedReader(t *testing.T) {
	const size = 60_000 // more than one read, the rest fits the pipe
	p := NewPlayer(fake(t, "head -c "+strconv.Itoa(size)+" /dev/zero"))
	out := &pausing{}
	if err := p.Play(context.Background(), "/x.wma", 0, out); err != nil {
		t.Errorf("err: %v", err)
	}
	if out.got != size {
		t.Errorf("got %d of %d bytes", out.got, size)
	}
}

// A child that keeps the output open does not keep a broken off play alive.
func TestPlayChildHoldsOn(t *testing.T) {
	p := NewPlayer(fake(t, "sleep 30 & printf x; wait"))
	ctx, cancel := context.WithCancel(context.Background())
	done := start(t, p, ctx)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * program.StopWait):
		t.Fatal("still playing")
	}
}
