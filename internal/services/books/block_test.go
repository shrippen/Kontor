package books

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// sureBooks lays so many different sure books into the inbox.
func (w intake) sureBooks(t *testing.T, n int) {
	t.Helper()
	for i := range n {
		tags := model.Tags{"ALBUM": {fmt.Sprintf("Fog %c", 'a'+i)}, "ARTIST": {fmt.Sprintf("Ann %c", 'a'+i)}, "ASIN": {fmt.Sprintf("B00000000%d", i)}}
		testkit.Audio(t, w.path(fmt.Sprintf("auto/Audiobooks/Fog %c/1.mp3", 'a'+i)), tags)
	}
}

// joinedNow counts the finished m4b in the work folder.
func (w intake) joinedNow(t *testing.T) int {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(w.folders[novels][model.RootWork], "*", "*"))
	must(t, err)
	return len(found)
}

// A disk that is full is full for all: one book tries, the others wait with it, and what
// was joined for nothing goes. Once one gets through, all do.
func TestAutoStopsAll(t *testing.T) {
	const books = 6
	for name, joins := range map[string]bool{"the library is full": false, "the work folder is full": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			answers.same = true
			full := !joins
			w.use(novels, fullDisk{apply.New(w.folders[novels], apply.Writable), &full})
			w.shelves[novels].Changes = w.changes[novels]
			if joins {
				w.joiner.do = func(context.Context, string) error { return syscall.ENOSPC }
			}
			w.sureBooks(t, books)
			for range 4 {
				w.watched(t)
				w.scanned(t)
			}
			if n := len(w.joiner.calls); n != 1 {
				t.Errorf("joined %d times", n)
			}
			if n := w.joinedNow(t); n != 0 {
				t.Errorf("%d joined files lie in work", n)
			}

			full, w.joiner.do = false, nil
			w.waited(t)
			for range books {
				w.watched(t)
				w.scanned(t)
			}
			if got := strings.Count(w.onShelf(t), ".m4b"); got != books || w.joinedNow(t) != 0 {
				t.Errorf("%d in the library, %d in work", got, w.joinedNow(t))
			}
		})
	}
}

// Without the program nothing of the files is read.
func TestAutoNoProgramFirst(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/2.mp3"), sureTags()) // reading would tell
	if err := w.preview(context.Background(), fogFolder, model.OriginAuto); !errors.Is(err, errNoJoiner) {
		t.Error(err)
	}
}

// What the catalogue does not surely know may be the same book.
func TestAutoUnclearShelf(t *testing.T) {
	shelf := func(name string, tags model.Tags) func(t *testing.T, w intake) {
		return func(t *testing.T, w intake) { testkit.Audio(t, w.library()+"/"+name, tags) }
	}
	for name, c := range map[string]struct {
		lay  func(t *testing.T, w intake)
		held model.BookHeld // of Fog by Ann Lee
	}{
		"damaged, the title in the folder": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Lee/2020 - FOG {Bob Ray}/x.m4b", "no sound")
		}, model.HeldTwin},
		"damaged, by the same author": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Lee, Ann/x/x.m4b", "no sound")
		}, model.HeldTwin},
		"damaged, nothing alike": {func(t *testing.T, w intake) {
			write(t, w.library()+"/Eve/Rain/x.m4b", "no sound")
		}, ""},
		"no ASIN, a longer title": {shelf("Ann Lee/Fog. A Novel/x.m4b", model.Tags{"ALBUM": {"Fog. A Novel"}, "ARTIST": {"Lee, Ann"}}), model.HeldTwin},
		"no ASIN, another author": {shelf("Eve/Fog. A Novel/x.m4b", model.Tags{"ALBUM": {"Fog. A Novel"}, "ARTIST": {"Eve"}}), ""},
		"two books in one folder": {func(t *testing.T, w intake) {
			shelf("Ann Lee/a.m4b", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			shelf("Ann Lee/fog.m4b", sureTags())(t, w)
		}, model.HeldTwin},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _ := newAuto(t)
			c.lay(t, w)
			w.scanned(t)
			testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
			w.watched(t)
			if c.held == "" {
				if got := w.onShelf(t); !strings.Contains(got, "Ann Lee/Fog/Fog.m4b") {
					t.Errorf("not taken in: %+v", w.arrival(t, fogFolder).Auto)
				}
				return
			}
			if got := w.onShelf(t); strings.Contains(got, "Ann Lee/Fog/Fog.m4b") {
				t.Fatalf("a second copy: %s", got)
			}
			if held := w.arrival(t, fogFolder).Held(); held != c.held {
				t.Errorf("held %q", held)
			}
		})
	}
}

// A book nobody may read now can be any: all wait until it is read.
func TestAutoShutBook(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		w, _ := newAuto(t)
		file := w.library() + "/Eve/Rain/x.m4b"
		testkit.Audio(t, file, sureTags())
		must(t, os.Chmod(file, 0))
		w.scanned(t)
		testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
		w.watched(t)
		found, err := w.Arrival(fogFolder)
		if err != nil || found.Held() != model.HeldCare || found.HeldMore() != novels+": Eve/Rain/x.m4b" {
			t.Fatalf("a second copy? %v, held %q, %s", err, found.Held(), found.HeldMore())
		}
		must(t, os.Chmod(file, 0o644))
		w.scanned(t)
		if held := w.arrival(t, fogFolder).Held(); held != model.HeldTwin {
			t.Errorf("read: held %q", held)
		}
	})
}

// The first pause is over at the next look of Watch.
func TestAutoPauseFitsBeat(t *testing.T) {
	asked := time.Now()
	book := model.WaitingBook{BookEntry: model.BookEntry{Audio: 1, Files: []model.BookFile{{Said: &model.BookSaid{ASIN: "B000000001"}}}}}
	for failures, beats := range map[int]time.Duration{1: 1, 2: 2, 3: 4, 9: 144, 1000: 144} { // a day at most
		book.Auto = &model.BookAuto{ASIN: "B000000001", Failures: failures, Asked: asked}
		if !due(book, asked.Add(beats*watch.Every-10*time.Second)) || due(book, asked.Add((beats-1)*watch.Every+time.Second)) {
			t.Errorf("after %d failures not at look %d", failures, beats)
		}
	}
}

// Days are played with a clock of their own: a look each beat.
//
//	300 books, of the first 80 Audible never says anything
func TestAutoAsksAllInADay(t *testing.T) {
	const books, lost = 300, 80
	w, answers := newAuto(t)
	now, got := time.Now(), map[string]time.Duration{}
	start := now
	w.in.now = func() time.Time { return now }
	answers.same, answers.book.Length = true, time.Hour // off: nothing is taken in
	answers.say = func(asin string) error {
		if asin < fmt.Sprintf("B%09d", lost) {
			return errors.New("no answer")
		}
		got[asin] = now.Sub(start)
		return nil
	}
	look, err := w.in.Waiting.Look()
	must(t, err)
	for i := range books {
		folder := fmt.Sprintf("auto/Audiobooks/%03d", i)
		said := &model.BookSaid{Title: fmt.Sprintf("Fog %d", i), Authors: []string{"Ann Lee"}, ASIN: fmt.Sprintf("B%09d", i)}
		_, err := w.in.Waiting.Put(look, model.WaitingBook{Library: novels, BookEntry: model.BookEntry{
			Folder: folder, Book: model.Book{Title: said.Title, Authors: said.Authors, ASIN: said.ASIN, Length: time.Second},
			AuthorFrom: model.FromTags, TitleFrom: model.FromTags, Audio: 1, Files: []model.BookFile{{File: model.File{Name: "1.mp3"}, Said: said}},
		}}, repos.DropPreview)
		must(t, err)
	}
	for range 24 * time.Hour / watch.Every {
		w.sift("")
		w.settled(t)
		now = now.Add(watch.Every)
	}
	if len(got) != books-lost {
		t.Errorf("%d of %d good books have an answer after a day; asked %d times", len(got), books-lost, len(answers.asked))
	}
}

// Files that fail with ffmpeg alone keep no good book back for a day.
func TestAutoTakesAllInADay(t *testing.T) {
	const books, bad = 9, 5
	w, answers := newAuto(t)
	now := time.Now()
	start := now
	w.in.now = func() time.Time { return now }
	answers.same = true
	w.joiner.do = func(_ context.Context, to string) error {
		if part := w.joiner.calls[len(w.joiner.calls)-1][0]; strings.HasPrefix(part, "bad") {
			return errors.New("ffmpeg cannot")
		}
		testkit.Audio(t, to, nil)
		return nil
	}
	w.sureBooks(t, books)
	for i := range bad {
		dir := w.path(fmt.Sprintf("auto/Audiobooks/Fog %c/", 'a'+i))
		must(t, os.Rename(dir+"/1.mp3", dir+"/bad.mp3"))
	}
	for range 80 { // as many beats as there may be bad books in half a day
		w.watched(t)
		w.scanned(t)
		if strings.Count(w.onShelf(t), ".m4b") == books-bad {
			break
		}
		now = now.Add(watch.Every)
	}
	if late := now.Sub(start); late > books*watch.Every {
		t.Errorf("all good books are in only after %v", late)
	}
	if n := w.joinedNow(t); n != 0 {
		t.Errorf("%d joined files lie in work", n)
	}
}

// Without enough room, or if nobody knows, nothing is read or joined; one that is
// smaller goes first next time.
func TestAutoRoom(t *testing.T) {
	for name, c := range map[string]struct {
		root model.Root
		err  error
	}{
		"work": {model.RootWork, nil}, "library": {model.RootLibrary, nil}, "trash": {model.RootTrash, nil}, "not known": {model.RootLibrary, syscall.EIO},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, answers := newAuto(t)
			answers.same = true
			short := true
			w.in.free = func(_ files.Folders, root model.Root) (int64, error) {
				if short && root == c.root {
					return roomLeft, c.err
				}
				return 1 << 40, nil
			}
			w.sureBooks(t, 2)
			w.watched(t)
			w.watched(t)
			if len(w.joiner.calls) != 0 {
				t.Errorf("joined %d", len(w.joiner.calls))
			}
			for _, folder := range []string{"auto/Audiobooks/Fog a", "auto/Audiobooks/Fog b"} {
				if found := w.arrival(t, folder); found.Held() != model.HeldRetry || !strings.Contains(found.HeldMore(), errNoRoom.Error()) {
					t.Errorf("%s: %q, %s", folder, found.Held(), found.HeldMore())
				}
			}
			short = false
			w.waited(t)
			for range 2 {
				w.watched(t)
				w.scanned(t)
			}
			if got := w.onShelf(t); strings.Count(got, ".m4b") != 2 {
				t.Errorf("in the library: %s", got)
			}
		})
	}
}

// What the owner had joined stays, whatever fails for Kontor.
func TestAutoKeepsPreviews(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	w.sureBooks(t, 2)
	w.pass(t)
	must(t, w.AskPreview("auto/Audiobooks/Fog b", nil))
	w.idle(t)
	w.joiner.do = func(_ context.Context, to string) error {
		testkit.Audio(t, to, nil)
		return errors.New("after it was made")
	}
	w.watched(t)
	if held := w.arrival(t, "auto/Audiobooks/Fog a").Held(); held != model.HeldRetry || w.joinedNow(t) != 1 {
		t.Errorf("held %q, %d joined", held, w.joinedNow(t))
	}
	if w.arrival(t, "auto/Audiobooks/Fog b").Change == nil {
		t.Error("the preview is gone")
	}
}

// The pause for all grows as long as the disk is full, whichever book tries, and after a
// restart; one that gets in ends it.
func TestAutoStopGrows(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	now := time.Now()
	w.in.now = func() time.Time { return now }
	w.joiner.do = func(context.Context, string) error { return errors.New("write: No space left on device") }
	w.sureBooks(t, 3)
	var tries []int
	for beat := range 16 {
		before := len(w.joiner.calls)
		w.watched(t)
		if len(w.joiner.calls) != before {
			tries = append(tries, beat)
		}
		if beat == 4 {
			w.restart(t)
			w.in.now = func() time.Time { return now }
			w.sells(t, answers)
		}
		now = now.Add(watch.Every)
	}
	if want := []int{0, 1, 3, 7, 15}; !slices.Equal(tries, want) {
		t.Errorf("tried at looks %v, want %v", tries, want)
	}
}

// Can the failure not be kept, all wait the same.
func TestAutoStopsUnkept(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	w.joiner.do = func(context.Context, string) error {
		if len(w.joiner.calls) == 1 {
			_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF auto ON waiting_books WHEN NEW.auto LIKE '%\"Fails\":1%' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
			if err != nil {
				t.Error(err)
			}
		}
		return syscall.ENOSPC
	}
	w.sureBooks(t, 3)
	for range 4 {
		w.watched(t)
	}
	if n := len(w.joiner.calls); n != 1 {
		t.Errorf("joined %d times", n)
	}
}
