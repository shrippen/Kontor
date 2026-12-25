package books

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// faults are what stops all books, whichever is tried.
var faults = []func(w *intake){
	func(*intake) {},
	func(w *intake) {
		w.in.room = func(files.Folders, model.Root) (files.Room, error) { return files.Room{}, nil }
	},
	func(w *intake) { w.in.Joiner = nil },
	func(w *intake) { w.joiner.do = func(context.Context, string) error { return syscall.ENOSPC } },
	func(w *intake) {
		w.joiner.do = func(context.Context, string) error { return errors.New("ffmpeg cannot") }
	},
}

// doubtful is the fault that may be the book's own: it stops all for a pause only, and the
// book for longer and longer.
const doubtful = 4

// halting is a jumble in which a fault comes and goes.
type halting struct {
	jumble
	fault int // of faults; 0: all is well
	gone  time.Duration
	news  int
	told  int // how often the pages told of a fault
}

// Whatever becomes of the books: the pages tell of a fault exactly while a new sure book
// would not get in for it.
func TestHaltsRule(t *testing.T) {
	var told atomic.Int32
	t.Run("cases", func(t *testing.T) {
		for _, seed := range seeds(120, 8) {
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				w := newIntake(t)
				j := halting{jumble: jumble{intake: &w, draw: rand.New(rand.NewPCG(182, seed)), his: map[string]string{}, since: map[string]int64{}}}
				j.play(t)
				told.Add(int32(j.told))
			})
		}
	})
	if t.Logf("told %d times", told.Load()); told.Load() == 0 {
		t.Error("the cases prove little")
	}
}

func (j *halting) play(t *testing.T) {
	t.Helper()
	j.arm()
	j.opens(t)
	j.furnish(t)
	for range 1 + j.draw.IntN(3) {
		j.arrives(t)
	}
	j.pass(t)
	steps := []func(*testing.T){j.breaks, j.breaks, j.breaks, j.begins, j.previews, j.cancels, j.takes, j.vanishes, j.twins, j.adds, j.lays, j.starts, j.readsOnly}
	for range 12 {
		steps[j.draw.IntN(len(steps))](t)
		j.agrees(t)
		if j.draw.IntN(4) > 0 {
			j.beat(t)
			j.agrees(t)
		}
		if j.draw.IntN(4) == 0 {
			j.proves(t)
		}
	}
	j.proves(t)
}

// arm sets clock and fault, which a restart forgets.
func (j *halting) arm() {
	start := time.Now()
	j.in.now = func() time.Time { return start.Add(j.gone) }
	j.in.room, j.in.Joiner, j.joiner.do = files.Folders.Room, j.joiner, nil
	faults[j.fault](j.intake)
}

func (j *halting) breaks(*testing.T) {
	j.fault = j.draw.IntN(len(faults))
	j.arm()
	j.log = append(j.log, fmt.Sprint("fault ", j.fault))
}

// beat is the next look.
func (j *halting) beat(t *testing.T) {
	t.Helper()
	j.gone += askPause
	j.arm()
	j.looks(t)
}

// halt is the failure the pages tell of, or nil.
func (j *halting) halt(t *testing.T) *Halt {
	t.Helper()
	halts, err := j.Halts(novels)
	must(t, err)
	for _, one := range halts {
		if one.Why == model.HeldRetry {
			j.told++
			return &one
		}
	}
	return nil
}

// agrees compares the pages with what the books say: one that never failed itself waits
// for what stops all.
func (j *halting) agrees(t *testing.T) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	var waits, stopped bool
	for _, book := range all {
		if book.Held() == model.HeldRetry {
			waits, stopped = true, stopped || noted(book.WaitingBook).Try.Fails == 0
		}
	}
	if halt := j.halt(t); halt != nil && !waits || halt == nil && stopped {
		t.Fatalf("told %+v, but books wait: %v, for all: %v; after %q", halt, waits, stopped, j.log)
	}
}

// proves lays a new sure book into the inbox once no pause runs, and looks what comes of it.
func (j *halting) proves(t *testing.T) {
	t.Helper()
	all, err := j.in.Waiting.All()
	must(t, err)
	if wait := stopOf(all).Stop.Sub(j.in.now()); wait > 0 {
		j.gone += wait
	}
	j.beat(t)
	if halt := j.halt(t); halt != nil && j.fault == 0 {
		t.Fatalf("told %+v, but nothing holds any book; after %q", halt, j.log)
	}

	folder := j.arrives(t)
	for range 3 { // others may come first, and each waits for a scan
		j.beat(t)
	}
	_, err = j.Arrival(folder)
	if j.fault == doubtful && err == nil {
		return
	}
	if in, halt := err != nil, j.halt(t); in != (j.fault == 0) || in != (halt == nil) {
		t.Fatalf("in: %v, told %+v, fault %d; after %q", in, halt, j.fault, j.log)
	}
}

// arrives lays a sure book into the inbox.
func (j *halting) arrives(t *testing.T) string {
	t.Helper()
	one := invent(j.draw, j.news)
	j.news++
	folder := newShelf + "new" + one.asin
	testkit.Audio(t, j.path(folder+"/1.mp3"), one.tags())
	j.log = append(j.log, "lay "+folder)
	return folder
}

func (j *halting) lays(t *testing.T) { j.arrives(t) }

// any is a waiting book; none has no Folder.
func (j *halting) any(t *testing.T) (out Arrival) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	if len(all) > 0 {
		out = all[j.draw.IntN(len(all))]
		j.log = append(j.log, "pick "+out.Folder)
	}
	return out
}

func (j *halting) previews(t *testing.T) {
	if one := j.any(t); one.Folder != "" && j.AskPreview(one.Folder, nil) == nil {
		j.log = append(j.log, "preview")
		j.settled(t)
	}
}

func (j *halting) cancels(t *testing.T) {
	if one := j.any(t); one.Folder != "" && j.AskPreview(one.Folder, nil) == nil {
		j.log = append(j.log, "cancel")
		j.StopPreview(one.Folder)
		j.settled(t)
	}
}

func (j *halting) vanishes(t *testing.T) {
	if one := j.any(t); one.Folder != "" {
		j.log = append(j.log, "remove")
		must(t, os.RemoveAll(j.path(one.Folder)))
	}
}

// twins has a waiting book in the library too.
func (j *halting) twins(t *testing.T) {
	one := j.any(t)
	if one.Folder == "" || asinOf(one.WaitingBook) == "" {
		return
	}
	j.log = append(j.log, "twin")
	book := one.Wanted()
	testkit.Audio(t, j.library()+"/Twin/"+asinOf(one.WaitingBook)+"/x.m4b", model.Tags{"ALBUM": {book.Title}, "ARTIST": book.Authors, "ASIN": {asinOf(one.WaitingBook)}})
	j.scanned(t)
}

func (j *halting) starts(t *testing.T) {
	j.restart(t)
	j.arm()
	j.opens(t)
	j.beat(t)
	j.log = append(j.log, "restart")
}

// readsOnly has Kontor start read-only for a while: that nothing is taken in is as set.
func (j *halting) readsOnly(t *testing.T) {
	j.restart(t)
	j.in.Queue = jobs.New() // never served
	j.log = append(j.log, "read-only")
	for range 2 {
		if halt := j.halt(t); halt != nil {
			t.Fatalf("read-only: told %+v; after %q", halt, j.log)
		}
		j.glance(context.Background())
	}
	j.starts(t)
}
