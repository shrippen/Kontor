package books

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/drivers/audnexus"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// sureTags are those of a book that is sure.
func sureTags() model.Tags {
	return model.Tags{"ALBUM": {"Fog"}, "ARTIST": {"Ann Lee"}, "ASIN": {"B000000001"}}
}

// with is sureTags with one tag otherwise; without a value it is missing.
func with(tag string, values ...string) model.Tags {
	out := sureTags()
	out[tag] = values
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
	if answers.book.Length == 0 {
		answers.book.Length = time.Minute
	}
	w.in.Asks, w.in.Audible, w.in.Audnexus = jobs.New(), answers, answers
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
	w.scanned(t)
	return answers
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

// settled waits until nothing goes on by itself.
func (w intake) settled(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(time.Millisecond) {
		w.turn.Lock()
		busy := w.in.auto.taking || w.in.auto.asking
		w.turn.Unlock()
		if !busy {
			w.idle(t)
			return
		}
	}
	t.Fatal("it does not end")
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
	files map[string]model.Tags
	set   func(t *testing.T, w intake, answers *shop)
	held  model.BookHeld // "": the page shows it anyway
	asked int
}

var doubts = map[string]doubt{
	"longer":        {files: oneFile(sureTags()), set: func(_ *testing.T, _ intake, s *shop) { s.book.Length = 2 * time.Minute }, held: model.HeldLength, asked: 1},
	"no length":     {files: oneFile(sureTags()), set: func(_ *testing.T, _ intake, s *shop) { s.book.Length = 0 }, held: model.HeldUnknown, asked: 1},
	"unknown there": {files: oneFile(sureTags()), set: func(_ *testing.T, _ intake, s *shop) { s.err = audnexus.ErrUnknown }, held: model.HeldUnknown, asked: 1},
	"another book":  {files: oneFile(sureTags()), set: func(_ *testing.T, _ intake, s *shop) { s.book.ASIN = "B000000009" }, held: model.HeldAway, asked: 1},
	"no ASIN":       {files: oneFile(with("ASIN")), held: model.HeldASIN},
	"an odd ASIN":   {files: oneFile(with("ASIN", "123")), held: model.HeldASIN},
	"no author":     {files: oneFile(with("ARTIST")), held: model.HeldTags},
	"one without ASIN": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/2.mp3": with("ASIN")},
		held: model.HeldASIN},
	"two ASIN": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/2.mp3": with("ASIN", "B000000002")},
		held: model.HeldASIN},
	"two books":             {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/2.mp3": with("ALBUM", "Sea")}},
	"loose beside a folder": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/More/1.mp3": sureTags()}},
	"two folders": {files: map[string]model.Tags{fogFolder + "/One/1.mp3": sureTags(), fogFolder + "/Two/1.mp3": sureTags()},
		held: model.HeldFolders},
	"a hidden folder": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), fogFolder + "/.more/1.mp3": sureTags()},
		held: model.HeldFolders},
	"two m4b": {files: map[string]model.Tags{fogFolder + "/1.m4b": sureTags(), fogFolder + "/2.m4b": sureTags()}},
	"loose":   {files: map[string]model.Tags{"auto/Audiobooks/1.m4b": sureTags()}},
	"twice in the inbox": {files: map[string]model.Tags{fogFolder + "/1.mp3": sureTags(), "auto/AudioDrama/x/1.mp3": sureTags()},
		held: model.HeldTwin},
	"there already": {files: oneFile(sureTags()), set: func(t *testing.T, w intake, _ *shop) {
		testkit.Audio(t, w.folders[plays][model.RootLibrary]+"/Any/x.m4b", with("ALBUM", "Other"))
	}, held: model.HeldTwin},
	"there without ASIN": {files: oneFile(sureTags()), set: func(t *testing.T, w intake, _ *shop) {
		testkit.Audio(t, w.folders[novels][model.RootLibrary]+"/Any/x.m4b", with("ASIN"))
	}, held: model.HeldTwin},
	"a library not all read": {files: oneFile(sureTags()), set: func(t *testing.T, w intake, _ *shop) {
		if err := w.shelves[plays].Books.SetShut(model.Shut{"Ann"}); err != nil {
			t.Fatal(err)
		}
	}, held: model.HeldLibrary},
	"its folder taken": {files: oneFile(sureTags()), set: func(t *testing.T, w intake, _ *shop) {
		write(t, w.folders[novels][model.RootLibrary]+"/Ann Lee/Fog/note.txt", "mine")
	}, held: model.HeldPlace, asked: 1},
	"not joined": {files: oneFile(sureTags()), set: func(_ *testing.T, w intake, _ *shop) {
		w.joiner.do = func(context.Context, string) error { return errors.New("no room") }
	}, held: model.HeldFailed, asked: 1},
}

// In doubt a book waits, with the reason; and Audible is asked only if nothing else
// holds it.
func TestAutoHeld(t *testing.T) {
	for name, c := range doubts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			for file, tags := range c.files {
				testkit.Audio(t, w.path(file), tags)
			}
			before := w.tree(t, novels, model.RootInbox)
			if c.set != nil {
				c.set(t, w, answers)
			}
			if name != "a library not all read" { // a scan would find it whole
				w.scanned(t)
			}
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
			if len(answers.asked) != c.asked {
				t.Errorf("asked %q", answers.asked)
			}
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
	const second = "auto/Audiobooks/Sea"
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	testkit.Audio(t, w.path(second+"/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}, "ASIN": {"B000000002"}})
	answers.err = audnexus.ErrBusy
	w.watched(t)
	w.watched(t)
	w.restart(t)
	w.sells(t, answers)
	w.watched(t)
	if len(answers.asked) != 1 || w.arrival(t, fogFolder).Held() != model.HeldAway || w.arrival(t, second).Held() != model.HeldAsk {
		t.Fatalf("asked %q, held %q", answers.asked, w.arrival(t, fogFolder).Held())
	}

	// Later. The other book is not in the shop.
	answers.err, answers.book.Length = nil, 3*time.Minute
	if err := w.note(fogFolder, func(auto *model.BookAuto) { auto.Asked = auto.Asked.Add(-askPause) }); err != nil {
		t.Fatal(err)
	}
	w.watched(t)
	if want := []string{"B000000001|uk", "B000000001|uk", "B000000002|uk"}; !slices.Equal(answers.asked, want) {
		t.Errorf("asked %q", answers.asked)
	}
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldLength {
		t.Errorf("held %q", held)
	}

	// Files come and go: the length of the ASIN is known.
	testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
	w.watched(t)
	if len(answers.asked) != 3 {
		t.Errorf("asked %q", answers.asked)
	}
}

func TestAutoWaitGrows(t *testing.T) {
	now := time.Now()
	book := model.WaitingBook{BookEntry: model.BookEntry{Audio: 1, Files: []model.BookFile{{Said: &model.BookSaid{ASIN: "B000000001"}}}}}
	for failures, wait := range map[int]time.Duration{1: askPause, 2: 2 * askPause, 4: 8 * askPause, 9: askLongest, 1000: askLongest} {
		book.Auto = &model.BookAuto{ASIN: "B000000001", Failures: failures, Asked: now.Add(-wait)}
		if !due(book, now) || due(book, now.Add(-time.Second)) {
			t.Errorf("after %d failures not %v", failures, wait)
		}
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
	for name, begin := range map[string]func(w intake) error{
		"a field":   func(w intake) error { return w.Save(fogFolder, Edits{FieldYear: "2020"}) },
		"a preview": func(w intake) error { return w.AskPreview(fogFolder, nil) },
		"a stopped one": func(w intake) error {
			err := w.AskPreview(fogFolder, nil)
			w.StopPreview(fogFolder)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.pass(t)
			if err := begin(w); err != nil {
				t.Fatal(err)
			}
			w.idle(t)
			w.watched(t)
			if found := w.arrival(t, fogFolder); found.Held() != "" || w.onShelf(t) != "" || len(answers.asked) != 0 {
				t.Errorf("held %q, asked %q", found.Held(), answers.asked)
			}
		})
	}
}

// Joining takes long: what holds the book by then holds it, and a new file is no
// part of what was joined.
func TestAutoLooksAgain(t *testing.T) {
	for name, meanwhile := range map[string]func(t *testing.T, w intake) (over func() error){
		"a folder shut": func(t *testing.T, w intake) func() error {
			if err := w.shelves[novels].Books.SetShut(model.Shut{"Ann Lee"}); err != nil {
				t.Error(err)
			}
			return func() error { return w.shelves[novels].Books.SetShut(nil) }
		},
		"a new file": func(t *testing.T, w intake) func() error {
			testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
			return func() error { return os.Remove(w.path(fogFolder + "/2.mp3")) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			var over func() error
			w.joiner.do = func(_ context.Context, to string) error {
				if over == nil {
					over = meanwhile(t, w)
				}
				testkit.Audio(t, to, nil)
				return nil
			}
			w.glance(context.Background())
			w.settled(t)
			if got := w.onShelf(t); got != "" || over == nil {
				t.Fatalf("taken in: %s", got)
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

// What went wrong is told, and not tried again until the files are others.
func TestAutoFailsOnce(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.joiner.do = func(context.Context, string) error { return errors.New("no room") }
	w.watched(t)
	w.watched(t)
	if found := w.arrival(t, fogFolder); len(w.joiner.calls) != 1 || found.Auto.Flaw != "no room" {
		t.Errorf("joined %d times, %+v", len(w.joiner.calls), found.Auto)
	}
	w.joiner.do = nil
	testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags())
	w.watched(t)
	if _, err := w.Arrival(fogFolder); !errors.Is(err, repos.ErrNoBook) {
		t.Errorf("still waits: %v", err)
	}
}

// A book with a disc nobody may look into is not whole, so it waits, unasked. With the
// right given it is taken in with that disc.
func TestAutoShutDisc(t *testing.T) {
	for name, mode := range map[string]os.FileMode{"shut": 0, "listed": 0o444} {
		t.Run(name, func(t *testing.T) {
			testkit.AsUser(t, func(t *testing.T) {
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
			})
		})
	}
}
