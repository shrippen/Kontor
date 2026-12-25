package books

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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
	"kontor/internal/testkit"
)

// clock is a time of its own; jobs read it while the test moves it.
type clock struct {
	start time.Time
	beats atomic.Int64
}

func newClock() *clock { return &clock{start: time.Now()} }

func (c *clock) beat()               { c.beats.Add(1) }
func (c *clock) gone() time.Duration { return time.Duration(c.beats.Load()) * watch.Every }
func (c *clock) now() time.Time      { return c.start.Add(c.gone()) }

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

// noSound lays a file nobody can hear into the library.
func noSound(name string) func(t *testing.T, w intake) {
	return func(t *testing.T, w intake) { write(t, w.library()+"/"+name, "no sound") }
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
		"two books as mp3": {func(t *testing.T, w intake) {
			shelf("Eve/Cloud.mp3", model.Tags{"ALBUM": {"Cloud"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})(t, w)
			shelf("Eve/x.mp3", sureTags())(t, w)
		}, model.HeldTwin},
		"two books, one of them nameless": {func(t *testing.T, w intake) {
			shelf("Ann Lee/1.m4a", with("ALBUM", "Rain", "ASIN", "B000000008"))(t, w)
			shelf("Ann Lee/2.m4a", nil)(t, w)
		}, model.HeldAuthor},
		"no right ASIN":                {shelf("Ann Lee/Fog. A Novel/x.m4b", with("ALBUM", "Fog. A Novel", "ASIN", "9783161484100")), model.HeldTwin},
		"a name in Latin-1":            {shelf("J\xf6rg/\xdcbung/x.m4b", sureTags()), model.HeldName},
		"damaged, whose nobody knows":  {func(t *testing.T, w intake) { write(t, w.library()+"/Rain/x.m4b", "no sound") }, model.HeldAuthor},
		"nameless, whose nobody knows": {shelf("Rain/x.m4b", nil), model.HeldAuthor},
		"chapters in the titles": {func(t *testing.T, w intake) {
			for _, name := range []string{"1", "2"} {
				shelf("Ann Lee/Rain/"+name+".mp3", with("ALBUM", "Rain", "ASIN", "B000000008", "TITLE", "Chapter "+name))(t, w)
			}
		}, ""},
		"discs": {func(t *testing.T, w intake) {
			for _, name := range []string{"1", "2"} {
				shelf("Ann Lee/Rain/CD"+name+"/1.mp3", with("ALBUM", "Rain (CD "+name+")", "ASIN", "B000000008"))(t, w)
			}
		}, ""},
		"no title, the author not on top":      {shelf("Krimis/Ann Lee/01/x.m4b", nil), model.HeldTwin},
		"damaged, the author not on top":       {noSound("Krimis/Ann Lee/01/x.m4b"), model.HeldTwin},
		"no ASIN, the author only in a folder": {shelf("Krimis/Ann Lee/Fog/x.m4b", with("ASIN", "", "ARTIST", "Bob Ray")), model.HeldTwin},
		"locked":                               {noSound("Ann Lee/2020 - Fog/Fog.aax"), model.HeldTwin},
		"locked, only the file says it":        {noSound("Neu/1/Fog.AA"), model.HeldTwin},
		"a film, the author not on top":        {noSound("Krimis/Ann Lee/01/1.mp4"), model.HeldTwin},
		"locked, in no folder":                 {noSound("Fog.aax"), model.HeldTwin},
		"locked, in no folder, another title":  {noSound("Rain.aax"), ""},
		"locked, nothing alike":                {noSound("Eve/Rain/Rain.aax"), ""},
		"damaged, written another way":         {func(t *testing.T, w intake) { write(t, w.library()+"/Anna Leigh/Föhn/x.m4b", "no sound") }, ""},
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

// The page names the file, as the catalogue does not have it.
func TestAutoLocked(t *testing.T) {
	w, _ := newAuto(t)
	write(t, w.library()+"/Ann Lee/2020 - Fog/Fog.aax", "no sound")
	w.scanned(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if more := w.arrival(t, fogFolder).HeldMore(); more != novels+": Ann Lee/2020 - Fog/Fog.aax" {
		t.Errorf("held by %q", more)
	}
	if cards, err := w.shelves[novels].Books.Cards(); err != nil || len(cards) != 0 {
		t.Errorf("in the catalogue: %v %v", cards, err)
	}

	must(t, os.RemoveAll(w.library()+"/Ann Lee/2020 - Fog"))
	w.scanned(t)
	if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
		t.Errorf("it is gone, in the library: %s", got)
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
		if err != nil || found.Held() != model.HeldCare || found.HeldMore() != novels+": Eve/Rain" {
			t.Fatalf("a second copy? %v, held %q, %s", err, found.Held(), found.HeldMore())
		}
		must(t, os.Chmod(file, 0o644))
		w.scanned(t)
		if held := w.arrival(t, fogFolder).Held(); held != model.HeldTwin {
			t.Errorf("read: held %q", held)
		}
	})
}

// A failure that could not be kept, after the change was turned around, is one of Kontor
// all the same: the book does not wait for the owner.
func TestAutoUnkeptTriesAgain(t *testing.T) {
	w, _ := newAuto(t)
	full := true
	w.use(novels, fullDisk{apply.New(w.folders[novels], apply.Writable), &full})
	w.shelves[novels].Changes = w.changes[novels]
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF auto ON waiting_books WHEN NEW.auto LIKE '%no space%' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	must(t, err)
	w.watched(t)
	_, err = w.db.Exec("DROP TRIGGER full")
	must(t, err)
	full = false
	w.waited(t)
	w.watched(t)
	if got := w.onShelf(t); got != "Ann Lee/Fog/Fog.m4b" {
		t.Errorf("held %q", w.arrival(t, fogFolder).Held())
	}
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
	const books, lost = 300 / raceShare, 80 / raceShare
	w, answers := newAuto(t)
	clock, got := newClock(), map[string]time.Duration{}
	w.in.now = clock.now
	answers.same, answers.book.Length = true, time.Hour // off: nothing is taken in
	answers.say = func(asin string) error {
		if asin < fmt.Sprintf("B%09d", lost) {
			return errors.New("no answer")
		}
		got[asin] = clock.gone()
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
	for range 24 * time.Hour / watch.Every / raceShare {
		w.sift("")
		w.settled(t)
		clock.beat()
	}
	if len(got) != books-lost {
		t.Errorf("%d of %d good books have an answer after a day; asked %d times", len(got), books-lost, len(answers.asked))
	}
}

// Files that fail with ffmpeg alone keep no good book back for a day.
func TestAutoTakesAllInADay(t *testing.T) {
	const books, bad = 9, 5
	w, answers := newAuto(t)
	clock := newClock()
	w.in.now = clock.now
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
		clock.beat()
	}
	if late := clock.gone(); late > books*watch.Every {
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
			w.in.room = func(_ files.Folders, root model.Root) (files.Room, error) {
				// Each root has a disk of its own.
				disk := uint64(slices.Index([]model.Root{model.RootInbox, model.RootWork, model.RootLibrary, model.RootTrash}, root))
				if short && root == c.root {
					return files.Room{Disk: disk, Free: roomLeft}, c.err
				}
				return files.Room{Disk: disk, Free: 1 << 40}, nil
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
	for _, said := range []string{"No space left on device", "Disk quota exceeded"} {
		for _, books := range []int{1, 3} {
			t.Run(fmt.Sprintf("%s, %d", said, books), func(t *testing.T) { stopGrows(t, said, books) })
		}
	}
}

func stopGrows(t *testing.T, said string, books int) {
	w, answers := newAuto(t)
	answers.same = true
	clock := newClock()
	w.in.now = clock.now
	w.joiner.do = func(context.Context, string) error { return errors.New("write: " + said) }
	w.sureBooks(t, books)
	var tries []int
	for beat := range 16 {
		before := len(w.joiner.calls)
		w.watched(t)
		if len(w.joiner.calls) != before {
			tries = append(tries, beat)
		}
		if beat == 4 {
			w.restart(t)
			w.in.now = clock.now
			w.sells(t, answers)
		}
		clock.beat()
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
			_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF auto ON waiting_books WHEN NEW.auto LIKE '%no space%' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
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

// What lies on one disk at the same time adds up.
func TestNeeds(t *testing.T) {
	const size = 100
	book := model.WaitingBook{BookEntry: model.BookEntry{Audio: 2, Files: []model.BookFile{{File: model.File{Size: size / 2}}, {File: model.File{Size: size / 2}}}}}
	finished := model.WaitingBook{BookEntry: model.BookEntry{Audio: 1, Files: []model.BookFile{{File: model.File{Name: "x.m4b", Size: size}}}}}
	on := func(inbox, work, library, trash uint64) map[model.Root]files.Room {
		return map[model.Root]files.Room{model.RootInbox: {Disk: inbox}, model.RootWork: {Disk: work}, model.RootLibrary: {Disk: library}, model.RootTrash: {Disk: trash}}
	}
	for name, c := range map[string]struct {
		book  model.WaitingBook
		rooms map[model.Root]files.Room
		want  map[uint64]int64
	}{
		"one disk":                {book, on(1, 1, 1, 1), map[uint64]int64{1: 2 * size}},
		"the inbox on another":    {book, on(1, 2, 2, 2), map[uint64]int64{2: 3 * size}},
		"each on its own":         {book, on(1, 2, 3, 4), map[uint64]int64{2: 2 * size, 3: size, 4: size}},
		"nothing to join":         {finished, on(1, 2, 3, 1), map[uint64]int64{3: size}},
		"nothing to join, by two": {finished, on(1, 2, 2, 2), map[uint64]int64{2: 2 * size}},
	} {
		if got := needs(c.book, c.rooms); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A catalogue that lacks what the files name holds all until the next scan, which reads
// each book once more.
func TestAutoOldCatalogue(t *testing.T) {
	w, _ := newAuto(t)
	testkit.Audio(t, w.library()+"/Eve/Rain/x.m4b", model.Tags{"ALBUM": {"Rain"}, "ARTIST": {"Eve"}, "ASIN": {"B000000008"}})
	w.scanned(t)
	_, err := w.db.Exec("UPDATE books SET said = ''")
	must(t, err)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.watched(t)
	if held := w.arrival(t, fogFolder).Held(); held != model.HeldScan {
		t.Errorf("held %q", held)
	}
	w.scanned(t)
	if got := w.onShelf(t); !strings.Contains(got, "Ann Lee/Fog/Fog.m4b") {
		t.Errorf("not taken in: %+v", w.arrival(t, fogFolder).Auto)
	}
}

// The menu, the tile and the list say of each book whose turn it is: one that is taken in
// is Kontor's, one it holds back the owner's.
func TestWaitingForOwner(t *testing.T) {
	w, answers := newAuto(t)
	answers.same = true
	w.sureBooks(t, 1)
	testkit.Audio(t, w.path("auto/Audiobooks/Sea/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	joining := make(chan model.Count, 1)
	w.joiner.do = func(_ context.Context, to string) error {
		n, err := w.Waiting()
		if err != nil {
			t.Error(err)
		}
		joining <- n
		testkit.Audio(t, to, nil)
		return nil
	}
	w.watched(t)
	if got := <-joining; got != (model.Count{All: 2, Working: 1}) {
		t.Errorf("%+v while the sure one is taken in", got)
	}
}

// A book that holds the inbox is one more to look after, also if nothing else is amiss.
func TestFoundBlocks(t *testing.T) {
	w := newIntake(t)
	w.shelves[novels].blocks.Store(&[]Block{{Library: novels, Why: model.HeldCare, Folders: []string{"Rain", "Sea"}}})
	if found, err := w.Found(); err != nil || found[novels].All != 2 || found[plays].All != 0 {
		t.Errorf("%v, %v", found, err)
	}
	if !strings.Contains(w.Unsure(), "Rain") {
		t.Error("the menu keeps the old number")
	}
}
