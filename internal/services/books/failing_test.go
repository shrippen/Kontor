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
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// faults are what stops all books, whichever is tried.
var faults = []func(w *intake){
	func(*intake) {},
	func(w *intake) { w.in.room = noRoom },
	func(w *intake) { w.in.Joiner = nil },
	func(w *intake) { w.joiner.do = func(context.Context, string) error { return syscall.ENOSPC } },
	func(w *intake) {
		w.joiner.do = func(context.Context, string) error { return errors.New("ffmpeg cannot") }
	},
}

// failingWays is a jumble in which a fault comes and goes.
type failingWays struct {
	jumble
	fault int // of faults; 0: all is well
	gone  time.Duration
	news  int
	told  int // how often books failed
}

// failing are the books of the one library the tests use whose tries failed.
func (w intake) failing(t *testing.T) Failing {
	t.Helper()
	out, err := w.Failing(novels)
	must(t, err)
	return out
}

// Whatever becomes of the books: as many are told to fail as say so in the list, and no
// try that failed is told as holding up all.
func TestFailingRule(t *testing.T) {
	var told atomic.Int32
	t.Run("cases", func(t *testing.T) {
		for _, seed := range seeds(120, 8) {
			t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
				t.Parallel()
				w := newIntake(t)
				j := failingWays{jumble: jumble{intake: &w, draw: rand.New(rand.NewPCG(182, seed)), his: map[string]string{}, since: map[string]int64{}}}
				j.play(t)
				told.Add(int32(j.told))
			})
		}
	})
	if t.Logf("told %d times", told.Load()); told.Load() == 0 {
		t.Error("the cases prove little")
	}
}

func (j *failingWays) play(t *testing.T) {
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
func (j *failingWays) arm() {
	start := time.Now()
	j.in.now = func() time.Time { return start.Add(j.gone) }
	j.in.room, j.in.Joiner, j.joiner.do = files.Folders.Room, j.joiner, nil
	faults[j.fault](j.intake)
}

func (j *failingWays) breaks(*testing.T) {
	j.fault = j.draw.IntN(len(faults))
	j.arm()
	j.log = append(j.log, fmt.Sprint("fault ", j.fault))
}

// beat is the next look.
func (j *failingWays) beat(t *testing.T) {
	t.Helper()
	j.gone += askPause
	j.arm()
	j.looks(t)
}

// agrees compares the number with what the books say.
func (j *failingWays) agrees(t *testing.T) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	var want Failing
	for _, book := range all {
		if book.Held() != model.HeldRetry {
			continue
		}
		if want.Count++; want.Count == 1 {
			want.Flaw = book.HeldMore()
		}
		want.Others = want.Others || book.HeldMore() != want.Flaw
	}
	if got := j.failing(t); got != want {
		t.Fatalf("told %+v, want %+v; after %q", got, want, j.log)
	}
	j.told += want.Count

	halts, err := j.Halts(novels)
	must(t, err)
	for _, one := range halts {
		if one.Why == model.HeldRetry {
			t.Fatalf("told that all are held up: %+v; after %q", one, j.log)
		}
	}
}

// proves lays a new sure book into the inbox once no pause runs, and looks what comes of it.
func (j *failingWays) proves(t *testing.T) {
	t.Helper()
	all, err := j.in.Waiting.All()
	must(t, err)
	if wait := stopOf(all).Stop.Sub(j.in.now()); wait > 0 {
		j.gone += wait
	}
	folder := j.arrives(t)
	for range 4 { // others may come first, and each waits for a scan
		j.beat(t)
		j.agrees(t)
	}
	_, err = j.Arrival(folder)
	if in := err != nil; in != (j.fault == 0) || !in && j.failing(t).Count == 0 {
		t.Fatalf("in: %v, told %+v, fault %d; after %q", in, j.failing(t), j.fault, j.log)
	}
}

// arrives lays a sure book into the inbox.
func (j *failingWays) arrives(t *testing.T) string {
	t.Helper()
	one := invent(j.draw, j.news)
	j.news++
	folder := newShelf + "new" + one.asin
	testkit.Audio(t, j.path(folder+"/1.mp3"), one.tags())
	j.log = append(j.log, "lay "+folder)
	return folder
}

func (j *failingWays) lays(t *testing.T) { j.arrives(t) }

// any is a waiting book; none has no Folder.
func (j *failingWays) any(t *testing.T) (out Arrival) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	if len(all) > 0 {
		out = all[j.draw.IntN(len(all))]
		j.log = append(j.log, "pick "+out.Folder)
	}
	return out
}

func (j *failingWays) previews(t *testing.T) {
	if one := j.any(t); one.Folder != "" && j.AskPreview(one.Folder, nil) == nil {
		j.log = append(j.log, "preview")
		j.settled(t)
	}
}

func (j *failingWays) cancels(t *testing.T) {
	if one := j.any(t); one.Folder != "" && j.AskPreview(one.Folder, nil) == nil {
		j.log = append(j.log, "cancel")
		j.StopPreview(one.Folder)
		j.settled(t)
	}
}

func (j *failingWays) vanishes(t *testing.T) {
	if one := j.any(t); one.Folder != "" {
		j.log = append(j.log, "remove")
		must(t, os.RemoveAll(j.path(one.Folder)))
	}
}

// twins has a waiting book in the library too.
func (j *failingWays) twins(t *testing.T) {
	one := j.any(t)
	if one.Folder == "" || asinOf(one.WaitingBook) == "" {
		return
	}
	j.log = append(j.log, "twin")
	book := one.Wanted()
	testkit.Audio(t, j.library()+"/Twin/"+asinOf(one.WaitingBook)+"/x.m4b", model.Tags{"ALBUM": {book.Title}, "ARTIST": book.Authors, "ASIN": {asinOf(one.WaitingBook)}})
	j.scanned(t)
}

func (j *failingWays) starts(t *testing.T) {
	j.restart(t)
	j.arm()
	j.opens(t)
	j.beat(t)
	j.log = append(j.log, "restart")
}

// readsOnly has Kontor start read-only for a while: the books say what they said.
func (j *failingWays) readsOnly(t *testing.T) {
	j.restart(t)
	j.in.Queue = jobs.New() // never served
	j.log = append(j.log, "read-only")
	for range 2 {
		j.agrees(t)
		j.glance(context.Background())
	}
	j.starts(t)
}

// Books that fail again and again wait up to a day for the next try, and are told in every
// minute of it, with a look each tenth. So is one that is tried just now: it failed before.
func TestFailingForDays(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		const minutes = 3 * 24 * 60 / raceShare
		for name, c := range map[string]struct {
			books int
			stop  func(t *testing.T, w intake)
		}{
			"work is shut": {3, func(t *testing.T, w intake) { shutWork(t, w) }},
			"one book":     {1, func(t *testing.T, w intake) { shutWork(t, w) }},
			"ffmpeg fails": {1, func(t *testing.T, w intake) {
				w.joiner.do = func(context.Context, string) error {
					if got := w.failing(t); len(w.joiner.calls) > 1 && got.Count != 1 {
						t.Errorf("try %d: told %+v", len(w.joiner.calls), got)
					}
					return errors.New("ffmpeg cannot")
				}
			}},
			"full disk": {3, func(_ *testing.T, w intake) { w.in.room = noRoom }},
		} {
			t.Run(name, func(t *testing.T) {
				w, answers := newAuto(t)
				answers.same = true
				var minute atomic.Int64
				start := time.Now()
				w.in.now = func() time.Time { return start.Add(time.Duration(minute.Load()) * time.Minute) }
				w.sureBooks(t, c.books)
				c.stop(t, w)
				missing := 0
				for ; minute.Load() < minutes; minute.Add(1) {
					if minute.Load()%int64(watch.Every/time.Minute) == 0 {
						w.watched(t)
					}
					if got := w.failing(t); got.Count != c.books || got.Flaw == "" {
						missing++
					}
				}
				if missing > 0 {
					t.Errorf("not told in %d of %d minutes", missing, minutes)
				}
			})
		}
	})
}

func noRoom(files.Folders, model.Root) (files.Room, error) { return files.Room{}, nil }

// shutWork makes the work folder one nobody may write into.
func shutWork(t *testing.T, w intake) {
	t.Helper()
	work := w.folders[novels][model.RootWork]
	must(t, os.MkdirAll(work, 0o755))
	must(t, os.Chmod(work, 0o555))
	t.Cleanup(func() { _ = os.Chmod(work, 0o755) })
}

// A failure that cannot be kept with its book is told without the reason.
func TestFailingUnkept(t *testing.T) {
	w, _ := newAuto(t)
	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF auto ON waiting_books WHEN NEW.auto LIKE '%ffmpeg is missing%' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	must(t, err)
	w.sift("")
	w.settled(t)
	if got := w.failing(t); got != (Failing{Count: 1}) {
		t.Errorf("told %+v", got)
	}
}

// The pages ask often: what the files of the books say is not read for them.
func TestFailingReadsNoFiles(t *testing.T) {
	w, _ := newAuto(t)
	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	_, err := w.db.Exec("UPDATE waiting_books SET entry = 'unread'")
	must(t, err)
	if got := w.failing(t); got.Count != 1 {
		t.Errorf("told %+v", got)
	}
}

// A change that is stuck, and a place that was taken when a book was last tried, have words
// of their own.
func TestFailingOtherWords(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	says := func(auto model.BookAuto, want int) {
		t.Helper()
		must(t, w.note(fogFolder, func(now *model.BookAuto) { *now = auto }))
		if got := w.failing(t); got.Count != want {
			t.Errorf("%+v: told %+v, want %d", auto, got, want)
		}
	}
	says(model.BookAuto{Held: model.HeldNext, Try: model.BookTry{End: model.HeldPlace, Flaw: "taken"}}, 0)
	says(model.BookAuto{Held: model.HeldNext, Try: model.BookTry{End: model.HeldRetry, Flaw: "full"}}, 1)
	says(model.BookAuto{Held: model.HeldRetry, Flaw: "full"}, 1)

	_, err := repos.NewChanges(w.db).Of(novels).Add(model.Change{Kind: model.ChangeImport, Folder: "Fog", State: model.StateStuck, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: fogFolder + "/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "1.mp3"}}}})
	must(t, err)
	if held := w.arrival(t, fogFolder).Held(); held != "" {
		t.Errorf("no use: held %q", held)
	}
	says(model.BookAuto{Held: model.HeldRetry, Flaw: "full"}, 0)
}
