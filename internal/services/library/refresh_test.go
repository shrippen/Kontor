package library

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"kontor/internal/drivers/navidrome"
)

// fake is a Navidrome that fails the first requests and may be scanning.
type fake struct {
	mu    sync.Mutex
	asked [][]string
	tried int
	fails int
	err   error
	busy  int // looks that find a scan running
}

func (f *fake) Scanning(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy == 0 {
		return false, nil
	}
	f.busy--
	return true, nil
}

func (f *fake) StartScan(ctx context.Context, folders []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tried++
	if f.tried <= f.fails {
		return f.err
	}
	f.asked = append(f.asked, folders)
	return ctx.Err()
}

func (f *fake) state() (tried int, asked [][]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tried, f.asked
}

var quick = pace{
	quiet: 30 * time.Millisecond, longest: 10 * time.Second,
	retry: time.Millisecond, attempts: 4,
	poll: time.Millisecond, busy: 10 * time.Second,
	last: time.Second,
}

// running starts the refresh and returns a stop that waits for its end.
func running(t *testing.T, f *fake, p pace) (*Refresh, func()) {
	t.Helper()
	r := NewRefresh(f)
	r.pace = p
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.Run(ctx)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("does not stop")
		}
	}
	t.Cleanup(stop)
	return r, stop
}

func until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("waited for " + what)
		}
	}
}

func asked(t *testing.T, f *fake, times int) [][]string {
	t.Helper()
	until(t, fmt.Sprint(times, " requests"), func() bool { _, got := f.state(); return len(got) >= times })
	_, got := f.state()
	return got
}

// log collects what is logged during the test.
type logged struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logged) has(text string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Contains(l.buf.String(), text)
}

func capture(t *testing.T) *logged {
	t.Helper()
	l := &logged{}
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(l, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	return l
}

func TestChangesAreAskedTogether(t *testing.T) {
	f := &fake{}
	r, _ := running(t, f, quick)
	r.Changed([]string{"B/2", "A/1"})
	r.Changed([]string{"A/1/CD1", "B/2"})

	asked(t, f, 1)
	time.Sleep(3 * quick.quiet)
	_, got := f.state()
	if want := [][]string{{"A/1", "B/2"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("asked %q", got)
	}
}

// Changes that never pause are asked for after the longest wait.
func TestLongestWait(t *testing.T) {
	f := &fake{}
	p := quick
	p.quiet, p.longest = time.Hour, 30*time.Millisecond
	r, _ := running(t, f, p)
	r.Changed([]string{"A"})
	asked(t, f, 1)
}

func TestTargets(t *testing.T) {
	many := make([]string, mostTargets+1)
	for i := range many {
		many[i] = fmt.Sprintf("A/%d", i)
	}
	for name, c := range map[string]struct{ in, want []string }{
		"twice":         {[]string{"A/x", "A/x"}, []string{"A/x"}},
		"below another": {[]string{"A/x/CD 1", "A/x", "A", "B/y"}, []string{"A", "B/y"}},
		"alike":         {[]string{"A", "A (live)", "A/x"}, []string{"A", "A (live)"}},
		"root":          {[]string{"A", "."}, nil},
		"hundred":       {many[:mostTargets], nil},
		"too many":      {many, nil},
	} {
		got := targets(c.in)
		if name == "hundred" {
			if len(got) != mostTargets {
				t.Errorf("%s: %d targets", name, len(got))
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestRetries(t *testing.T) {
	f := &fake{fails: 3, err: errors.New("down")}
	r, _ := running(t, f, quick)
	r.Changed([]string{"A"})
	asked(t, f, 1)
	if tried, _ := f.state(); tried != 4 {
		t.Errorf("tried %d", tried)
	}
}

// After the last try the folders wait for the next change.
func TestGivesUp(t *testing.T) {
	log := capture(t)
	f := &fake{fails: quick.attempts, err: errors.New("down")}
	r, _ := running(t, f, quick)
	r.Changed([]string{"A"})
	until(t, "the warning", func() bool { return log.has("the next change tries again") })
	if tried, got := f.state(); tried != quick.attempts || len(got) != 0 {
		t.Fatalf("tried %d, asked %q", tried, got)
	}

	r.Changed([]string{"B"})
	if got := asked(t, f, 1); !reflect.DeepEqual(got[0], []string{"A", "B"}) {
		t.Errorf("asked %q", got)
	}
}

func TestRefusedOnlyOnce(t *testing.T) {
	log := capture(t)
	f := &fake{fails: 99, err: fmt.Errorf("%w: wrong user", navidrome.ErrRefused)}
	r, _ := running(t, f, quick)
	r.Changed([]string{"A"})
	until(t, "the warning", func() bool { return log.has("the next change tries again") })
	if tried, _ := f.state(); tried != 1 {
		t.Errorf("tried %d", tried)
	}
}

func TestWaitsForRunningScan(t *testing.T) {
	f := &fake{busy: 3}
	r, _ := running(t, f, quick)
	r.Changed([]string{"A"})
	asked(t, f, 1)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.busy != 0 {
		t.Errorf("did not wait: %d", f.busy)
	}
}

func TestScanTooLong(t *testing.T) {
	log := capture(t)
	f := &fake{busy: 1 << 30}
	p := quick
	p.busy = 20 * time.Millisecond
	r, _ := running(t, f, p)
	r.Changed([]string{"A"})
	until(t, "the warning", func() bool { return log.has("already running") })
	if tried, _ := f.state(); tried != 0 {
		t.Errorf("tried %d", tried)
	}
	if !r.waiting() {
		t.Error("the folders are gone")
	}
}

// Stopping asks for what waits, also during a batch, a pause or a scan.
func TestStopAsksOnce(t *testing.T) {
	for name, c := range map[string]struct {
		f *fake
		p func(*pace)
	}{
		"batch": {&fake{}, func(p *pace) { p.quiet, p.longest = time.Hour, time.Hour }},
		"pause": {&fake{fails: 1, err: errors.New("down")}, func(p *pace) { p.retry = time.Hour }},
		"scan":  {&fake{busy: 1 << 30}, func(p *pace) { p.poll = time.Hour }},
	} {
		p := quick
		c.p(&p)
		r, stop := running(t, c.f, p)
		r.Changed([]string{"A"})
		if name == "pause" {
			until(t, "the first try", func() bool { tried, _ := c.f.state(); return tried == 1 })
		}
		stop()
		if _, got := c.f.state(); !reflect.DeepEqual(got, [][]string{{"A"}}) {
			t.Errorf("%s: asked %q", name, got)
		}
	}
}

// A request that hangs does not hold up the stop.
type hanging struct{ fake }

func (h *hanging) StartScan(ctx context.Context, _ []string) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestStopHasAnEnd(t *testing.T) {
	r := NewRefresh(&hanging{})
	r.pace = quick
	r.pace.last = 20 * time.Millisecond
	r.Changed([]string{"A"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	started := time.Now()
	r.Run(ctx)
	if time.Since(started) > 5*time.Second {
		t.Error("hangs")
	}
}

func TestFlush(t *testing.T) {
	f := &fake{}
	r := NewRefresh(f)
	if err := r.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if tried, _ := f.state(); tried != 0 {
		t.Errorf("asked with nothing to tell: %d", tried)
	}

	r.Changed([]string{"A"})
	f.busy = 1
	if err := r.Flush(context.Background()); !errors.Is(err, errScanning) {
		t.Errorf("busy: %v", err)
	}
	if _, got := f.state(); len(got) != 1 {
		t.Errorf("asked %q", got)
	}
}

// Navidrome drops what it is asked while a scan runs: stopping then must
// not pass for told.
func TestStopWhileScanning(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })

	r := NewRefresh(&fake{busy: 1})
	r.pace = quick
	r.Changed([]string{"A/B"})
	r.farewell()
	if !strings.Contains(log.String(), errScanning.Error()) {
		t.Errorf("no warning, log: %q", log.String())
	}
}
