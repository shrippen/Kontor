package books

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/drivers/audnexus"
	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// sureTags are those of a book that is sure.
func sureTags() model.Tags {
	return model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann Lee"}, "ASIN": {"B000000001"}}
}

// with is sureTags with one tag otherwise, and more in pairs; without a value it is missing.
func with(tag string, values ...string) model.Tags {
	out := sureTags()
	if len(values) == 0 {
		out[tag] = nil
		return out
	}
	out[tag] = values[:1]
	for i := 1; i+1 < len(values); i += 2 {
		out[values[i]] = []string{values[i+1]}
	}
	return out
}

// newAuto is two libraries that were read, with a shop to ask.
func newAuto(t *testing.T) (intake, *shop) {
	t.Helper()
	w := newIntake(t)
	answers := &shop{book: audibleFog}
	answers.book.Length = 0
	return w, w.sells(t, answers)
}

// sells has the shop answer. A file of the tests is a moment long.
func (w intake) sells(t *testing.T, answers *shop) *shop {
	t.Helper()
	w.serve(t, answers)
	w.scanned(t)
	return answers
}

// serve is sells before any library is read.
func (w intake) serve(t *testing.T, answers *shop) {
	t.Helper()
	if answers.book.Length == 0 {
		answers.book.Length = time.Minute
	}
	w.in.Asks, w.in.Audible, w.in.Audnexus, w.in.Covers = jobs.New(), answers, answers, answers
	w.UseChapters(noChapters{})
	for _, lib := range w.shelves {
		lib.Shop = "uk"
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { w.in.Asks.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	for !w.in.Asks.Serving() {
		time.Sleep(time.Millisecond)
	}
}

// waited has every pause be over.
func (w intake) waited(t *testing.T) {
	t.Helper()
	all, err := w.in.Waiting.All()
	must(t, err)
	for _, book := range all {
		must(t, w.note(book.Folder, func(auto *model.BookAuto) {
			auto.Asked = auto.Asked.Add(-askLongest)
			if !auto.Try.Again.IsZero() {
				auto.Try.Again = auto.Try.Again.Add(-askLongest)
			}
			if !auto.Try.Stop.IsZero() {
				auto.Try.Stop = auto.Try.Stop.Add(-askLongest)
			}
		}))
	}
	w.turn.Lock()
	defer w.turn.Unlock()
	w.in.auto.askFrom, w.in.auto.stop.Stop, w.in.auto.rest = time.Time{}, time.Time{}, map[string]rest{}
}

func (w intake) scanned(t *testing.T) {
	t.Helper()
	for _, name := range w.Names() {
		if _, err := w.Scan(context.Background(), name, atOnce); err != nil {
			t.Fatal(err)
		}
	}
	w.settled(t)
}

// settled waits until nothing goes on by itself. A job queues the next as its last act,
// so between two of them nothing seems to go on: only the second quiet look counts.
func (w intake) settled(t *testing.T) {
	t.Helper()
	quiet := 0
	for end := time.Now().Add(time.Minute); quiet < 2; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("it does not end")
		}
		if w.in.Asks.Serving() {
			drained(t, w.in.Asks)
		}
		w.idle(t)
		w.turn.Lock()
		if quiet++; w.in.auto.taking || w.in.auto.asking {
			quiet = 0
		}
		w.turn.Unlock()
	}
}

// watched is one look at the inbox as Watch has it.
func (w intake) watched(t *testing.T) {
	t.Helper()
	w.glance(context.Background())
	w.settled(t)
}

func (w intake) onShelf(t *testing.T) string { return names(w.tree(t, novels, model.RootLibrary)) }

// A sure book is taken in without a word of the owner. Audible is asked once, for
// nothing but the ASIN; and what the owner takes back stays.
func TestAutoTakesIn(t *testing.T) {
	w, answers := newAuto(t)
	for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.path(fogFolder+"/"+name), sureTags())
	}
	testkit.Audio(t, w.path("auto/Audiobooks/Sea/a.m4b"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	inbox := w.tree(t, novels, model.RootInbox)
	w.watched(t)

	if got := w.onShelf(t); !strings.Contains(got, "Ann Lee/Fog/Fog.m4b") || strings.Contains(got, "Sea") {
		t.Errorf("in the library: %s", got)
	}
	if !slices.Equal(answers.asked, []string{"B000000001|uk"}) {
		t.Errorf("asked %q", answers.asked)
	}
	trash := w.tree(t, novels, model.RootTrash)
	if len(trash) != 2 || len(w.tree(t, novels, model.RootInbox)) != len(inbox)-2 {
		t.Errorf("in the trash: %s", names(trash))
	}
	if held := w.arrival(t, "auto/Audiobooks/Sea").Held(); held != model.HeldASIN {
		t.Errorf("the other: %q", held)
	}

	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 || all[0].Origin != model.OriginAuto {
		t.Fatalf("%+v, %v", all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	w.scanned(t)
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldTried || len(answers.asked) != 1 || w.onShelf(t) != "" {
		t.Errorf("taken back: %q, asked %q", held, answers.asked)
	}
}

// oneFile is a book of one file.
func oneFile(tags model.Tags) map[string]model.Tags {
	return map[string]model.Tags{fogFolder + "/1.mp3": tags}
}

// doubt is a book that is not sure.
type doubt struct {
	files map[string]model.Tags // nil: one that would be sure
	set   func(t *testing.T, w intake, answers *shop)
	held  model.BookHeld // "": the page shows it anyway
	tries int            // questions and tries to take it in, however many rounds there are
	again int            // more of them after a pause; 0: only something else can help
}

// said sets what the shop has.
func said(change func(*shop)) func(*testing.T, intake, *shop) {
	return func(_ *testing.T, _ intake, answers *shop) { change(answers) }
}

// fails has every joining end so. One question for the length comes before it.
func fails(err error) func(*testing.T, intake, *shop) {
	return func(_ *testing.T, w intake, _ *shop) {
		w.joiner.do = func(context.Context, string) error { return err }
	}
}

// broken is a program for chapters that fails.
type broken struct{}

func (broken) Chapters(context.Context, string) ([]model.Chapter, error) {
	return nil, os.ErrDeadlineExceeded
}

// noChapters is one that finds none.
type noChapters struct{}

func (noChapters) Chapters(context.Context, string) ([]model.Chapter, error) { return nil, nil }

func twoFiles(second model.Tags) map[string]model.Tags {
	return map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/2.mp3": second}
}

// doubts are the ways a book can go that is not taken in: each has a label, and either a
// pause or an end. Those of titles are in TestAutoTitles, those that only last a moment
// in TestAutoLooksAgain.
var doubts = map[string]doubt{
	// What Audible says.
	"longer":              {set: said(func(s *shop) { s.book.Length = 2 * time.Minute }), held: model.HeldLength, tries: 1},
	"no length":           {set: said(func(s *shop) { s.book.Length = 0 }), held: model.HeldUnknown, tries: 1},
	"unknown there":       {set: said(func(s *shop) { s.err = audnexus.ErrUnknown }), held: model.HeldUnknown, tries: 1},
	"another ASIN there":  {set: said(func(s *shop) { s.book.ASIN = "B000000009" }), held: model.HeldAnswer, tries: 1, again: 1},
	"an odd answer":       {set: said(func(s *shop) { s.err = audnexus.ErrAnswer }), held: model.HeldAnswer, tries: 1, again: 1},
	"too many questions":  {set: said(func(s *shop) { s.err = audnexus.ErrBusy }), held: model.HeldBusy, tries: 1, again: 1},
	"Audible not reached": {set: said(func(s *shop) { s.err = context.DeadlineExceeded }), held: model.HeldAway, tries: 1, again: 1},

	// What its files say.
	"no ASIN":               {files: oneFile(with("ASIN")), held: model.HeldASIN},
	"one without ASIN":      {files: twoFiles(with("ASIN")), held: model.HeldASIN},
	"an odd ASIN":           {files: oneFile(with("ASIN", "123")), held: model.HeldASINs},
	"two ASIN":              {files: twoFiles(with("ASIN", "B000000002")), held: model.HeldASINs},
	"no author":             {files: oneFile(with("ARTIST")), held: model.HeldTags},
	"two books":             {files: twoFiles(with("ALBUM", "Sea"))},
	"loose beside a folder": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/More/1.mp3": sureTags()}},
	"two folders": {files: map[string]model.Tags{fogFolder + "/One/1.mp3": sureTags(), fogFolder + "/Two/1.mp3": sureTags()},
		held: model.HeldFolders},
	"a hidden folder": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/.more/1.mp3": sureTags()},
		held: model.HeldFolders},
	"two m4b": {files: map[string]model.Tags{fogFolder + "/1.m4b": sureTags(), fogFolder + "/2.m4b": sureTags()}},
	"loose":   {files: map[string]model.Tags{"auto/Audiobooks/1.m4b": sureTags()}},
	"no chapters read": {files: map[string]model.Tags{fogFolder + "/1.m4b": sureTags()},
		set: func(_ *testing.T, w intake, _ *shop) { w.UseChapters(broken{}) }, held: model.HeldUnread},
	"no program for chapters": {set: func(_ *testing.T, w intake, _ *shop) { w.UseChapters(nil) }, held: model.HeldUnread},

	// What there is already.
	"twice in the inbox": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), "auto/AudioDrama/x/1.mp3": sureTags()},
		held: model.HeldTwin},
	"there already": {set: func(t *testing.T, w intake, _ *shop) {
		testkit.Audio(t, w.folders[plays][model.RootLibrary]+"/Any/x.m4b", with("ALBUM", "Other"))
	}, held: model.HeldTwin},
	"there without ASIN": {set: func(t *testing.T, w intake, _ *shop) {
		testkit.Audio(t, w.library()+"/Any/x.m4b", with("ASIN"))
	}, held: model.HeldTwin},
	"a library not all readable": {set: func(t *testing.T, w intake, _ *shop) {
		must(t, w.shelves[plays].Books.SetShut(model.Shut{"Ann"}))
	}, held: model.HeldLibrary},
	"another library not there": {set: func(t *testing.T, w intake, _ *shop) {
		must(t, os.Rename(w.folders[plays][model.RootLibrary], w.folders[plays][model.RootLibrary]+"2"))
		if _, err := w.Scan(context.Background(), plays, atOnce); err == nil {
			t.Error("read all the same")
		}
	}, held: model.HeldScan},

	// What fails once it is taken in: a question comes before.
	"its folder taken": {set: func(t *testing.T, w intake, _ *shop) {
		write(t, w.library()+"/Ann Lee/Fog/note.txt", "mine")
	}, held: model.HeldPlace, tries: 2, again: 1},
	"its library without a mark": {set: func(t *testing.T, w intake, _ *shop) {
		marks, err := filepath.Glob(w.library() + "/.kontor*")
		if err != nil || len(marks) == 0 {
			t.Fatal(marks, err)
		}
		for _, mark := range marks {
			must(t, os.RemoveAll(mark))
		}
	}, held: model.HeldRetry, tries: 2, again: 1},
	"no room":         {set: fails(syscall.ENOSPC), held: model.HeldRetry, tries: 2, again: 1},
	"damaged":         {set: fails(errDamaged), held: model.HeldFailed, tries: 2},
	"imported before": {set: fails(change.ErrImported), held: model.HeldTwin, tries: 2},
}

// unscanned are those a scan would put right.
var unscanned = []string{"a library not all readable", "another library not there", "its library without a mark"}

// tries counts what Kontor began by itself.
func (w intake) tries(t *testing.T, answers *shop) int {
	t.Helper()
	all, err := w.in.Waiting.All()
	must(t, err)
	out := len(answers.asked)
	for _, book := range all {
		out += noted(book).Try.Fails
	}
	return out
}

// arrange is a doubt set up and read, with the inbox as it was before.
func arrange(t *testing.T, name string, c doubt) (intake, *shop, map[string]string) {
	t.Helper()
	w, answers := newAuto(t)
	if c.files == nil {
		c.files = oneFile(sureTags())
	}
	for file, tags := range c.files {
		testkit.Audio(t, w.path(file), tags)
	}
	before := w.tree(t, novels, model.RootInbox)
	if c.set != nil {
		c.set(t, w, answers)
	}
	if !slices.Contains(unscanned, name) {
		w.scanned(t)
	}
	return w, answers, before
}

// In doubt a book waits, with the reason; Audible is asked only if nothing else holds it;
// and whatever fails is not tried again at once.
func TestAutoHeld(t *testing.T) {
	for name, c := range doubts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers, before := arrange(t, name, c)
			holds := func(tries int) {
				t.Helper()
				w.watched(t)
				w.watched(t)
				all, err := w.Arrivals()
				if err != nil || len(all) == 0 {
					t.Fatalf("%v, %v", all, err)
				}
				for _, found := range all {
					if found.Held() != c.held {
						t.Errorf("%s: held %q", found.Folder, found.Held())
					}
				}
				if got := w.tries(t, answers); got != tries {
					t.Errorf("tried %d times, want %d", got, tries)
				}
			}
			holds(c.tries)
			w.waited(t)
			holds(c.tries + c.again)
			if len(w.tree(t, novels, model.RootInbox)) != len(before) || len(w.tree(t, novels, model.RootTrash)) != 0 {
				t.Error("it left the inbox")
			}
		})
	}
}

// Audible out of order is asked again after a while, about one book at a time, also
// after a restart; its answer is kept.
func TestAutoAsksRarely(t *testing.T) {
	w, answers := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	testkit.Audio(t, w.path(second+"/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}, "ASIN": {"B000000002"}})
	answers.err = audnexus.ErrBusy
	w.watched(t)
	w.watched(t)
	w.restart(t)
	w.sells(t, answers)
	w.watched(t)
	if len(answers.asked) != 1 || w.arrival(t, fogFolder).Held() != model.HeldBusy || w.arrival(t, second).Held() != model.HeldAsk {
		t.Fatalf("asked %q, held %q", answers.asked, w.arrival(t, fogFolder).Held())
	}

	// Later. The one never asked about comes first; it is not in the shop.
	answers.err, answers.book.Length = nil, 3*time.Minute
	later := func(folder string) {
		must(t, w.note(folder, func(auto *model.BookAuto) { auto.Asked = auto.Asked.Add(-askPause) }))
		w.watched(t)
	}
	later(fogFolder)
	later(second)
	if want := []string{"B000000001|uk", "B000000002|uk", "B000000001|uk", "B000000002|uk"}; !slices.Equal(answers.asked, want) {
		t.Errorf("asked %q", answers.asked)
	}
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldLength {
		t.Errorf("held %q", held)
	}

	// Files come and go: the length of the ASIN is known.
	testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
	w.watched(t)
	if len(answers.asked) != 4 {
		t.Errorf("asked %q", answers.asked)
	}
}

// While read-only nothing is asked and nothing taken in.
func TestAutoReadOnly(t *testing.T) {
	w, answers := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.in.Queue = jobs.New() // nobody serves it
	w.glance(context.Background())
	if found := w.arrival(t, fogFolder); len(answers.asked) != 0 || found.Auto != nil || w.onShelf(t) != "" {
		t.Errorf("asked %q, %+v", answers.asked, found.Auto)
	}
}

// What the owner has begun with is his: also a preview he stopped.
func TestAutoLeavesOwner(t *testing.T) {
	for name, c := range map[string]struct {
		begin func(w intake) error
		held  model.BookHeld // "": the page shows the preview
	}{
		"a field":   {func(w intake) error { return w.Save(fogFolder, Edits{FieldYear: "2020"}) }, model.HeldOwner},
		"a preview": {func(w intake) error { return w.AskPreview(fogFolder, nil) }, ""},
		"a stopped one": {func(w intake) error {
			err := w.AskPreview(fogFolder, nil)
			w.StopPreview(fogFolder)
			return err
		}, model.HeldOwner},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.pass(t)
			if err := c.begin(w); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			w.watched(t)
			if found := w.arrival(t, fogFolder); found.Held() != c.held || w.onShelf(t) != "" || len(answers.asked) != 0 {
				t.Errorf("held %q, asked %q", found.Held(), answers.asked)
			}
		})
	}
}

// Joining takes long: what holds the book by then holds it, and a new file is no
// part of what was joined.
func TestAutoLooksAgain(t *testing.T) {
	for name, c := range map[string]struct {
		held      model.BookHeld
		meanwhile func(t *testing.T, w intake) (over func() error)
	}{
		"a folder shut": {model.HeldLibrary, func(t *testing.T, w intake) func() error {
			if err := w.shelves[novels].Books.SetShut(model.Shut{"Ann Lee"}); err != nil {
				t.Error(err)
			}
			return func() error { return w.shelves[novels].Books.SetShut(nil) }
		}},
		"a new file": {model.HeldMoving, func(t *testing.T, w intake) func() error {
			testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
			return func() error { return os.Remove(w.path(fogFolder + "/2.mp3")) }
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			var over func() error
			w.joiner.do = func(_ context.Context, to string) error {
				if over == nil {
					over = c.meanwhile(t, w)
				}
				testkit.Audio(t, to, nil)
				return nil
			}
			w.glance(context.Background())
			w.settled(t)
			if got := w.onShelf(t); got != "" || over == nil {
				t.Fatalf("taken in: %s", got)
			}
			if held := w.arrival(t, fogFolder).Held(); held != c.held {
				t.Errorf("held %q", held)
			}
			if err := over(); err != nil {
				t.Fatal(err)
			}
			w.watched(t)
			if !strings.Contains(w.onShelf(t), "Ann Lee/Fog/Fog.m4b") {
				t.Errorf("not taken in later: %+v", w.arrival(t, fogFolder).Auto)
			}
		})
	}
}

// What went wrong is told; other files are tried at once, and the pause grows only as
// long as they are the same.
func TestAutoOtherFiles(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.joiner.do = func(context.Context, string) error { return errors.New("no room") }
	w.watched(t)
	w.waited(t)
	w.watched(t)
	found := w.arrival(t, fogFolder)
	if failure := found.Auto.Try; found.HeldMore() != "no room" || failure.Fails != 2 || time.Until(failure.Again) < askPause {
		t.Errorf("%q, %+v", found.HeldMore(), failure)
	}
	testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
	w.watched(t)
	if failure := w.arrival(t, fogFolder).Auto.Try; len(w.joiner.calls) != 3 || failure.Fails != 1 {
		t.Errorf("joined %d times, %+v", len(w.joiner.calls), failure)
	}
	w.joiner.do = nil
	testkit.Audio(t, w.path(fogFolder+"/3.mp3"), sureTags())
	w.watched(t)
	if _, err := w.Arrival(fogFolder); !errors.Is(err, repos.ErrNoBook) {
		t.Errorf("still waits: %v", err)
	}
}

// fullDisk is a disk that is full while a book is taken in.
type fullDisk struct {
	change.Writer
	full *bool
}

func (d fullDisk) Do(step model.Step) error {
	if *d.full {
		return syscall.ENOSPC
	}
	return d.Writer.Do(step)
}

// A change of Kontor that failed and was turned around holds the book no longer than any
// other failure; one of the owner does.
func TestAutoChangeFailed(t *testing.T) {
	w, _ := newAuto(t)
	full := true
	w.use(novels, fullDisk{apply.New(w.folders[novels], apply.Writable), &full})
	w.shelves[novels].Changes = w.changes[novels]
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldRetry || w.onShelf(t) != "" {
		t.Fatalf("held %q", held)
	}
	full = false
	w.watched(t)
	if w.onShelf(t) != "" {
		t.Error("tried again at once")
	}
	w.waited(t)
	w.watched(t)
	if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
		t.Errorf("not taken in: %q, %+v", got, w.arrival(t, fogFolder).Auto)
	}
}

// A sure book says that its turn comes, but not while nothing is taken in.
func TestAutoNext(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	var held model.BookHeld
	w.joiner.do = func(_ context.Context, to string) error {
		held = w.arrival(t, fogFolder).Auto.Held
		return errors.New("no room")
	}
	w.watched(t)
	if held != model.HeldNext {
		t.Errorf("held %q", held)
	}
	book := model.WaitingBook{Auto: &model.BookAuto{Held: model.HeldNext}}
	if (Arrival{WaitingBook: book}).Held() != "" || (Arrival{WaitingBook: book, Writes: true}).Held() != model.HeldNext {
		t.Error("told while read-only, or not at all")
	}
}

// A book with a disc nobody may look into is not whole, so it waits, unasked. With the
// right given it is taken in with that disc.
func TestAutoShutDisc(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for name, mode := range map[string]os.FileMode{"shut": 0, "listed": 0o444} {
			t.Run(name, func(t *testing.T) { shutDisc(t, mode) })
		}
	})
}

func shutDisc(t *testing.T, mode os.FileMode) {
	w, answers := newAuto(t)
	for _, disc := range []string{"CD1", "CD2"} {
		testkit.Audio(t, w.path(fogFolder+"/"+disc+"/1.mp3"), sureTags())
	}
	disc := w.path(fogFolder + "/CD2")
	testkit.Close(t, disc)
	must(t, os.Chmod(disc, mode))
	w.watched(t)
	w.watched(t)
	if found := w.arrival(t, fogFolder); found.Problem != model.BookUnread || len(answers.asked) != 0 || w.onShelf(t) != "" {
		t.Errorf("%q, asked %q, in the library: %s", found.Problem, answers.asked, w.onShelf(t))
	}

	must(t, os.Chmod(disc, 0o755))
	w.watched(t)
	if trash := w.tree(t, novels, model.RootTrash); w.onShelf(t) != "Ann Lee/Fog/Fog.m4b" || len(trash) != 2 {
		t.Errorf("in the library: %s, in the trash: %s", w.onShelf(t), names(trash))
	}
}
