package library

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"kontor/internal/drivers/navidrome"
)

// Telling Navidrome what changed (A-07):
//
//	Changed ─► pending folders ─► quiet ─► wait while it scans ─► startScan
//	               ▲                                                 │
//	               └──────────── kept while the request fails ───────┘

// mostTargets is how many folders are named; with more, all is read.
const mostTargets = 100

var errScanning = errors.New("a scan is already running in Navidrome")

// Scanner is the server that reads the library (drivers/navidrome).
type Scanner interface {
	Scanning(ctx context.Context) (bool, error)
	StartScan(ctx context.Context, folders []string) error
}

// pace says when to ask.
type pace struct {
	quiet    time.Duration // no change for this long ends a batch
	longest  time.Duration // a batch waits no longer than this
	retry    time.Duration // first pause after a failure, then doubled
	attempts int
	poll     time.Duration // between two looks at a running scan
	busy     time.Duration // longest wait for a running scan
	last     time.Duration // for the request when the server stops
}

var usualPace = pace{
	quiet: 30 * time.Second, longest: 5 * time.Minute,
	retry: 10 * time.Second, attempts: 6,
	poll: 10 * time.Second, busy: 30 * time.Minute,
	last: 5 * time.Second,
}

// Refresh collects the folders that changed and has them read.
type Refresh struct {
	scanner Scanner
	pace    pace
	changed chan struct{}

	mu      sync.Mutex
	pending map[string]bool
}

// NewRefresh returns a Refresh that asks scanner.
func NewRefresh(scanner Scanner) *Refresh {
	return &Refresh{scanner: scanner, pace: usualPace, changed: make(chan struct{}, 1), pending: map[string]bool{}}
}

// Changed notes folders of the library; it never blocks.
func (r *Refresh) Changed(folders []string) {
	r.keep(folders)
	select {
	case r.changed <- struct{}{}:
	default:
	}
}

// Run has the changes read until ctx ends, several at once, then asks a
// last time for what still waits.
func (r *Refresh) Run(ctx context.Context) {
	defer r.farewell()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.changed:
		}
		if !r.settle(ctx) {
			return
		}
		r.deliver(ctx)
	}
}

// Flush asks once, now, if something waits: for a command that ends. A
// running scan is not waited for, but reported.
func (r *Refresh) Flush(ctx context.Context) error {
	if !r.waiting() {
		return nil
	}
	busy, err := r.scanner.Scanning(ctx)
	if err != nil {
		return err
	}
	if err := r.send(ctx); err != nil {
		return err
	}
	if busy {
		return errScanning
	}
	return nil
}

// settle waits until no change came for a while; false if ctx ended.
func (r *Refresh) settle(ctx context.Context) bool {
	end := time.After(r.pace.longest)
	quiet := time.NewTimer(r.pace.quiet)
	defer quiet.Stop()
	for {
		select {
		case <-ctx.Done():
			return false
		case <-r.changed:
			quiet.Reset(r.pace.quiet)
		case <-quiet.C:
			return true
		case <-end:
			return true
		}
	}
}

// deliver asks until it worked or giving up; the folders then wait for the
// next change.
func (r *Refresh) deliver(ctx context.Context) {
	pause := r.pace.retry
	for attempt := 1; r.waiting(); attempt++ {
		err := r.idle(ctx)
		if err == nil {
			err = r.send(ctx)
		}
		if err == nil {
			slog.Info("Navidrome reads the changes")
			return
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, navidrome.ErrRefused) || errors.Is(err, errScanning) || attempt >= r.pace.attempts {
			slog.Warn("Navidrome was not told about changes; the next change tries again", "attempts", attempt, "err", err)
			return
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
		pause *= 2
	}
}

// idle waits while a scan runs: a request made then would be dropped.
func (r *Refresh) idle(ctx context.Context) error {
	end := time.Now().Add(r.pace.busy)
	for {
		busy, err := r.scanner.Scanning(ctx)
		if err != nil || !busy {
			return err
		}
		if time.Now().After(end) {
			return errScanning
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(r.pace.poll):
		}
	}
}

// send asks for what waits now and keeps it if that fails.
func (r *Refresh) send(ctx context.Context) error {
	r.mu.Lock()
	folders := slices.Collect(maps.Keys(r.pending))
	clear(r.pending)
	r.mu.Unlock()

	err := r.scanner.StartScan(ctx, targets(folders))
	if err != nil {
		r.keep(folders)
	}
	return err
}

// farewell asks once more when the server stops, without waiting for a
// running scan.
func (r *Refresh) farewell() {
	if !r.waiting() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), r.pace.last)
	defer cancel()
	if err := r.send(ctx); err != nil {
		slog.Warn("Navidrome was not told about changes", "err", err)
	}
}

func (r *Refresh) keep(folders []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, folder := range folders {
		r.pending[path.Clean(folder)] = true // "" becomes ".", the whole library
	}
}

func (r *Refresh) waiting() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.pending) > 0
}

// targets drops folders that lie in another one. nil means the whole
// library: it is one of them, or there are too many.
func targets(folders []string) []string {
	named := map[string]bool{}
	for _, folder := range folders {
		named[folder] = true
	}
	if named["."] {
		return nil
	}

	var out []string
	for folder := range named {
		if !below(folder, named) {
			out = append(out, folder)
		}
	}
	if len(out) > mostTargets {
		return nil
	}
	slices.Sort(out)
	return out
}

// below says whether a parent of folder is named too.
func below(folder string, named map[string]bool) bool {
	for at := strings.LastIndexByte(folder, '/'); at > 0; at = strings.LastIndexByte(folder, '/') {
		folder = folder[:at]
		if named[folder] {
			return true
		}
	}
	return false
}
