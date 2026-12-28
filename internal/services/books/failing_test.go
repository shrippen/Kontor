package books

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// phased is a library that asks what the pages say before each step of a change, forth and
// back, and may have no room for the last ones.
type phased struct {
	change.Writer
	ask  func()
	full *bool
}

func (p phased) Do(step model.Step) error {
	p.ask()
	if *p.full && step.To.Root == model.RootTrash && step.From.Root == model.RootInbox {
		return syscall.ENOSPC // the m4b lies in the library by then: it is taken back
	}
	return p.Writer.Do(step)
}

// phases has ask called in each phase of a try: before the files are joined, meanwhile, and
// at each step in the library. full says that these fail in the end.
func (w *intake) phases(t *testing.T, full *bool, ask func()) {
	t.Helper()
	w.use(novels, phased{apply.New(w.folders[novels], apply.Writable), ask, full})
	w.restart(t)
	w.asks(ask)
}

// asks is the part of phases a restart forgets.
func (w intake) asks(ask func()) {
	w.in.room = func(folders files.Folders, root model.Root) (files.Room, error) { ask(); return folders.Room(root) }
	w.joiner.do = func(_ context.Context, to string) error { ask(); testkit.Audio(w.joiner.t, to, nil); return nil }
}

// faults are what stops all books, whichever is tried.
var faults = []func(w *intake){
	func(*intake) {},
	func(w *intake) { w.in.room = noRoom },
	func(w *intake) { w.in.Joiner = nil },
	func(w *intake) { w.joiner.do = func(context.Context, string) error { return syscall.ENOSPC } },
	func(*intake) {}, // libraryFull
	func(w *intake) {
		w.joiner.do = func(context.Context, string) error { return errors.New("ffmpeg cannot") }
	},
}

// libraryFull is the fault that shows in the library only.
const libraryFull = 4

// failingWays is a jumble in which a fault comes and goes.
type failingWays struct {
	jumble
	fault int // of faults; 0: all is well
	gone  time.Duration
	news  int
	told  int // how often books failed

	full   bool              // for libraryFull
	failed map[string]string // by folder: the files with which books failed, by the last look
}

// failing are the books of the one library the tests use whose tries failed.
func (w intake) failing(t *testing.T) model.Failing {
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
		for _, seed := range seeds(120, 3) {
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
	j.phases(t, &j.full, func() { j.stillTold(t) })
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
	j.in.Joiner, j.full = j.joiner, j.fault == libraryFull
	j.asks(func() { j.stillTold(j.joiner.t) })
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

// didFail says whether a book of the list failed, as its label and the last try say.
func didFail(book Arrival) bool {
	held, last := noted(book.WaitingBook).Held, noted(book.WaitingBook).Try
	if owner := book.Held() == model.HeldOwner; owner || book.Held() == model.HeldRetry {
		return !owner
	}
	return (reaches[held] == passing || held == model.HeldScan) && last.End == model.HeldRetry && last.Flaw != "" && failsOf(book.WaitingBook) > 0
}

// agrees compares the number with what the books say.
func (j *failingWays) agrees(t *testing.T) {
	t.Helper()
	all, err := j.Arrivals()
	must(t, err)
	failed := map[string]string{}
	for _, book := range all {
		if didFail(book) {
			failed[book.Folder] = Shown(FilesOf(book.WaitingBook))
		}
	}
	if got := j.failing(t); got.Count != len(failed) || (got.Flaw == "") != (len(failed) == 0) {
		t.Fatalf("told %+v, want %q; after %q", got, failed, j.log)
	}
	j.told += len(failed)
	j.failed = failed

	halts, err := j.Halts(novels)
	must(t, err)
	for _, one := range halts {
		if one.Why == model.HeldRetry {
			t.Fatalf("told that all are held up: %+v; after %q", one, j.log)
		}
	}
}

// stillTold is asked amid a try: what failed before counts on, unless it got other files,
// got in, or became the owner's.
func (j *failingWays) stillTold(t *testing.T) {
	all, err := j.Arrivals()
	if err != nil {
		t.Error(err)
	}
	want := 0
	for _, book := range all {
		if didFail(book) && j.failed[book.Folder] == Shown(FilesOf(book.WaitingBook)) {
			want++
		}
	}
	if got, err := j.Failing(novels); err != nil || got.Count < want {
		t.Errorf("amid a try: told %+v, want %d, %v; after %q", got, want, err, j.log)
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
// minute of it, with a look each tenth, and in every phase of a try.
func TestFailingForDays(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for name, c := range map[string]struct {
			books int
			stop  func(t *testing.T, w intake)
		}{
			"work is shut": {3, shutWork},
			"ffmpeg fails": {1, func(_ *testing.T, w intake) {
				fails := w.joiner.do
				w.joiner.do = func(ctx context.Context, to string) error { return errors.Join(fails(ctx, to), errors.New("cannot")) }
			}},
			"full disk":       {3, func(_ *testing.T, w intake) { w.in.room = noRoom }},
			"library is full": {1, func(*testing.T, intake) {}},
		} {
			t.Run(name, func(t *testing.T) {
				w := newIntake(t)
				full, tries := true, 0
				states := map[model.ChangeState]bool{}
				w.phases(t, &full, func() { tries += w.amidTry(t, c.books, states) })
				w.sells(t, &shop{same: true, book: model.Book{ASIN: audibleFog.ASIN, Title: "Fog"}})
				var minute atomic.Int64
				start := time.Now()
				w.in.now = func() time.Time { return start.Add(time.Duration(minute.Load()) * time.Minute) }
				w.sureBooks(t, c.books)
				c.stop(t, w)
				missing := 0
				for ; minute.Load() < failingMinutes; minute.Add(1) {
					if minute.Load()%int64(watch.Every/time.Minute) == 0 {
						w.watched(t)
					}
					if got := w.failing(t); got.Count != c.books || got.Flaw == "" {
						missing++
					}
				}
				if missing > 0 {
					t.Errorf("not told in %d of %d minutes", missing, failingMinutes)
				}
				if c.books == 1 && tries == 0 || name == "library is full" && !(states[model.StateRunning] && states[model.StateReverting]) {
					t.Errorf("no use: asked %d times, in %v", tries, states)
				}
			})
		}
	})
}

// amidTry asks amid a try of one that failed before: then it is told.
func (w intake) amidTry(t *testing.T, books int, states map[model.ChangeState]bool) int {
	all, err := w.in.Waiting.All()
	if err != nil || len(all) != books || books > 1 || noted(all[0]).Try.Fails < 2 {
		return 0
	}
	newest, err := w.changes[novels].List(1)
	if err != nil {
		t.Error(err)
	}
	state := model.ChangeState("")
	if len(newest) > 0 {
		state = newest[0].State
	}
	states[state] = true
	if got, err := w.Failing(novels); err != nil || got.Count != 1 || got.Flaw == "" {
		t.Errorf("amid try %d, the change is %q: told %+v, %v", noted(all[0]).Try.Fails, state, got, err)
	}
	return 1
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
	if got := w.failing(t); got != (model.Failing{Count: 1}) {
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

// counts says whether a book counts that never failed, that failed, and that failed with the
// change of its try not over.
type counts struct{ fresh, failed, open bool }

var never, always, before = counts{}, counts{true, true, true}, counts{false, true, true}

// labelCounts has every label.
var labelCounts = map[model.BookHeld]counts{
	"": never, // no round saw it yet

	// It failed, or waits for one that did.
	model.HeldRetry: always,

	// Kontor goes on by itself: one that failed is not in yet.
	model.HeldNext: before, model.HeldMoving: before, model.HeldScan: before,
	model.HeldAsk: before, model.HeldAway: before, model.HeldBusy: before, model.HeldAnswer: before,

	// It came in before, unless that is the try that is not over.
	model.HeldTried: {false, false, true},

	// Its own reason, which its row gives. Kontor tries it no more.
	model.HeldShown: never, model.HeldOwner: never, model.HeldUnread: never, model.HeldFolders: never,
	model.HeldASIN: never, model.HeldASINs: never, model.HeldTags: never, model.HeldTwin: never,
	model.HeldUnknown: never, model.HeldLength: never, model.HeldPlace: never, model.HeldFailed: never,

	// Halts tells it.
	model.HeldLibrary: never, model.HeldCare: never, model.HeldName: never, model.HeldAuthor: never,
}

// Every label, with what became of the last try, of the change and of the book: a new label
// fails here until it is said whether such a book counts.
func TestFailingStates(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	files := Shown(FilesOf(w.arrival(t, fogFolder).WaitingBook))
	failed := model.BookTry{End: model.HeldRetry, Flaw: "full", Files: files, Fails: 1}
	says := func(what string, auto model.BookAuto, want bool) {
		t.Helper()
		must(t, w.note(fogFolder, func(now *model.BookAuto) { *now = auto }))
		if got := w.failing(t); (got.Count == 1) != want {
			t.Errorf("%q, %s: told %+v, want %v", auto.Held, what, got, want)
		}
	}
	_, err := repos.NewChanges(w.db).Of(novels).Add(model.Change{Kind: model.ChangeImport, Folder: "Fog", State: model.StateFailed, Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepMove, From: model.Place{Root: model.RootInbox, Rel: fogFolder + "/1.mp3"}, To: model.Place{Root: model.RootTrash, Rel: "1.mp3"}}}})
	must(t, err)
	becomes := func(state model.ChangeState) {
		t.Helper()
		_, err := w.db.Exec("UPDATE changes SET state = ?", state)
		must(t, err)
	}

	for _, held := range append(heldReasons(t), "") {
		want, known := labelCounts[held]
		if !known {
			t.Errorf("%q: say whether such a book counts", held)
		}
		becomes(model.StateFailed)
		says("never failed", model.BookAuto{Held: held}, want.fresh)
		says("failed", model.BookAuto{Held: held, Try: failed}, want.failed)
		says("the owner's", model.BookAuto{Held: held, Try: failed, Owner: true}, false)
		if held != model.HeldRetry {
			other, place := failed, failed
			other.Files, place.End = "others", model.HeldPlace
			says("failed with other files", model.BookAuto{Held: held, Try: other}, false)
			says("failed for its place", model.BookAuto{Held: held, Try: place}, false)
		}
		for _, state := range []model.ChangeState{model.StateRunning, model.StateReverting} {
			becomes(state)
			says(string(state), model.BookAuto{Held: held, Try: failed}, want.open)
		}
		becomes(model.StateStuck)
		says("stuck", model.BookAuto{Held: held, Try: failed}, false)
	}

	// What else takes a book from Kontor, whatever its label.
	becomes(model.StateFailed)
	for _, c := range []string{"problem = 'broken'", "gone = 1", "draft = '{}'", "search = '{}'", "offer = '{}'", "taken = '{}'", "chapters = '{}'", "library = 'AudioDrama'"} {
		says("as it was", model.BookAuto{Held: model.HeldRetry, Try: failed}, true)
		column, _, _ := strings.Cut(c, " = ")
		var old any
		must(t, w.db.QueryRow("SELECT "+column+" FROM waiting_books").Scan(&old))
		_, err := w.db.Exec("UPDATE waiting_books SET " + c)
		must(t, err)
		if got := w.failing(t); got.Count != 0 {
			t.Errorf("%s: told %+v", c, got)
		}
		_, err = w.db.Exec("UPDATE waiting_books SET "+column+" = ?", old)
		must(t, err)
	}
}

// A reason that cannot be kept is not replaced by the one before.
func TestFailingOldReason(t *testing.T) {
	w := newIntake(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	must(t, w.note(fogFolder, func(auto *model.BookAuto) {
		*auto = model.BookAuto{Held: model.HeldRetry, Try: model.BookTry{End: model.HeldRetry, Flaw: "first", Fails: 2}}
	}))
	if got := w.failing(t); got != (model.Failing{Count: 1}) {
		t.Errorf("told %+v", got)
	}
}
