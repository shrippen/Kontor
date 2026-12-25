package books

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"kontor/internal/files"
	"kontor/internal/files/watch"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// reach is how far a reason reaches.
type reach int

const (
	oneBook  reach = iota + 1 // it is about the book: its row says it
	allBooks                  // nothing is taken in: the pages say that Kontor is held up
	passing                   // it is over by itself
)

// Every reason a book can be held for is one of the three. A new one fails here until
// it is sorted, and one that holds all until Halts tells it.
var reaches = map[model.BookHeld]reach{
	model.HeldShown: oneBook, model.HeldOwner: oneBook, model.HeldUnread: oneBook,
	model.HeldTried: oneBook, model.HeldFolders: oneBook, model.HeldASIN: oneBook,
	model.HeldASINs: oneBook, model.HeldTags: oneBook, model.HeldTwin: oneBook,
	model.HeldUnknown: oneBook, model.HeldLength: oneBook, model.HeldPlace: oneBook,
	model.HeldFailed: oneBook,

	model.HeldLibrary: allBooks, model.HeldScan: allBooks, model.HeldCare: allBooks,
	model.HeldName: allBooks, model.HeldAuthor: allBooks, model.HeldRetry: allBooks,

	// Audible is asked again, and only books it has not spoken of wait.
	model.HeldAsk: passing, model.HeldAway: passing, model.HeldBusy: passing,
	model.HeldAnswer: passing, model.HeldNext: passing, model.HeldMoving: passing,
}

// heldReasons reads the reasons the model declares.
func heldReasons(t *testing.T) (out []model.BookHeld) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "../../model/book.go", nil, 0)
	must(t, err)
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if of, ok := spec.Type.(*ast.Ident); ok && of.Name == "BookHeld" {
			value, err := strconv.Unquote(spec.Values[0].(*ast.BasicLit).Value)
			must(t, err)
			out = append(out, model.BookHeld(value))
		}
		return true
	})
	return out
}

// halted are the reasons the libraries tell.
func (w intake) halted(t *testing.T) (out []model.BookHeld) {
	t.Helper()
	for _, name := range w.Names() {
		halts, err := w.Halts(name)
		must(t, err)
		for _, one := range halts {
			out = append(out, one.Why)
		}
	}
	return out
}

// What holds a book by itself is not told as holding up Kontor, and all else is.
func TestHaltsOfDoubts(t *testing.T) {
	for name, c := range doubts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, _, _ := arrange(t, name, c)
			w.watched(t)
			w.watched(t)
			if got, want := w.halted(t), reaches[c.held] == allBooks; (len(got) > 0) != want {
				t.Errorf("held %q, told %q", c.held, got)
			}
		})
	}
}

// arranged arranges each reason that holds all.
var arranged = map[model.BookHeld]func(t *testing.T, w intake){
	model.HeldLibrary: func(t *testing.T, w intake) { must(t, w.shelves[plays].Books.SetShut(model.Shut{"Ann"})) },
	model.HeldScan:    failedScan,
	model.HeldCare:    unclearBooks(model.HeldCare),
	model.HeldName:    unclearBooks(model.HeldName),
	model.HeldAuthor:  unclearBooks(model.HeldAuthor),
	model.HeldRetry: func(t *testing.T, w intake) {
		w.shelves[plays].check(errors.New("the disk is read-only"))
	},
}

func failedScan(t *testing.T, w intake) {
	w.shelves[plays].partial.Store(true)
	w.shelves[plays].progress.set(Progress{Err: "is it mounted?"})
}

func unclearBooks(why model.BookHeld) func(*testing.T, intake) {
	return func(_ *testing.T, w intake) {
		w.shelves[plays].blocks.Store(&[]Block{{Library: plays, Why: why, Folders: []string{"Rain"}}})
	}
}

func TestHaltsAll(t *testing.T) {
	for _, why := range heldReasons(t) {
		t.Run(string(why), func(t *testing.T) {
			if reaches[why] == 0 {
				t.Fatal("say in reaches how far it reaches")
			}
			if reaches[why] != allBooks {
				return
			}
			arrange := arranged[why]
			if arrange == nil {
				t.Fatal("it holds all: say in arranged how it comes about, and have Halts tell it")
			}
			w := newIntake(t)
			w.scanned(t)
			if got := w.halted(t); len(got) != 0 {
				t.Fatalf("told %q before", got)
			}
			arrange(t, w)
			if got := w.halted(t); len(got) != 1 || got[0] != why {
				t.Errorf("told %q, want %q", got, why)
			}
		})
	}
}

// A scan that runs, or one that is still to come, is over by itself.
func TestHaltsScanRuns(t *testing.T) {
	w := newIntake(t)
	w.scanned(t)
	for _, now := range []Progress{{Running: true}, {}} {
		w.shelves[plays].partial.Store(true)
		w.shelves[plays].progress.set(now)
		if got := w.halted(t); len(got) != 0 {
			t.Errorf("%+v: told %q", now, got)
		}
	}
}

// A failure that cannot be kept with its book is told all the same, and no longer than
// the book waits.
func TestHaltsUnkept(t *testing.T) {
	w, _ := newAuto(t)
	clock := newClock()
	w.in.now = clock.now
	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.pass(t)
	_, err := w.db.Exec("CREATE TRIGGER full BEFORE UPDATE OF auto ON waiting_books WHEN NEW.auto LIKE '%ffmpeg is missing%' BEGIN SELECT RAISE(ABORT, 'disk full'); END")
	must(t, err)
	w.sift("")
	w.settled(t)
	_, err = w.db.Exec("DROP TRIGGER full")
	must(t, err)
	for range 2 {
		if got := w.halted(t); len(got) != 1 || got[0] != model.HeldRetry {
			t.Errorf("told %q", got)
		}
		clock.beat()
	}
	must(t, os.RemoveAll(w.path(fogFolder)))
	w.watched(t)
	if got := w.halted(t); len(got) != 0 {
		t.Errorf("no book waits: told %q", got)
	}
}

// What stops all is told until a book gets in, not only while its pause runs: the pages
// and the books say the same in every minute of an hour, with a look each tenth.
func TestHaltsEachMinute(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for name, c := range map[string]struct{ stop, free func(t *testing.T, w intake) }{
			"full disk": {
				func(_ *testing.T, w intake) {
					w.in.room = func(files.Folders, model.Root) (files.Room, error) { return files.Room{}, nil }
				},
				func(_ *testing.T, w intake) { w.in.room = files.Folders.Room },
			},
			"no program": {
				func(_ *testing.T, w intake) { w.in.Joiner = nil },
				func(_ *testing.T, w intake) { w.in.Joiner = w.joiner },
			},
			"read-only library": {
				func(t *testing.T, w intake) { must(t, os.Chmod(w.library(), 0o555)) },
				func(t *testing.T, w intake) { must(t, os.Chmod(w.library(), 0o755)) },
			},
		} {
			t.Run(name, func(t *testing.T) {
				w, answers := newAuto(t)
				answers.same = true
				var minutes atomic.Int64
				start := time.Now()
				w.in.now = func() time.Time { return start.Add(time.Duration(minutes.Load()) * time.Minute) }
				w.sureBooks(t, 2)
				c.stop(t, w)
				for range 60 {
					w.eachMinute(t, minutes.Load())
					minutes.Add(1)
				}

				// It is not over when the cause is gone: nobody knows before a book is tried.
				c.free(t, w)
				w.eachMinute(t, 1)
				for range 10 { // a book that failed often waits longer than the others
					w.watched(t)
					all, err := w.Arrivals()
					must(t, err)
					if len(all) == 1 {
						break
					}
					minutes.Add(int64(watch.Every / time.Minute))
				}
				if got := w.onShelf(t); strings.Count(got, ".m4b") != 1 || len(w.halted(t)) != 0 {
					t.Errorf("in the library %q, told %q", got, w.halted(t))
				}
			})
		}
	})
}

// eachMinute looks if it is time to, and has the pages say what the waiting books do.
func (w intake) eachMinute(t *testing.T, minute int64) {
	t.Helper()
	if minute%int64(watch.Every/time.Minute) == 0 {
		w.watched(t)
	}
	all, err := w.Arrivals()
	must(t, err)
	halts, err := w.Halts(novels)
	must(t, err)
	if len(all) != 2 || len(halts) != 1 {
		t.Fatalf("minute %d: %d books wait, told %q", minute, len(all), halts)
	}
	for _, book := range all {
		if halts[0].Why != book.Held() || halts[0].Flaw != book.HeldMore() {
			t.Errorf("minute %d: told %q, %s: %q %q", minute, halts, book.Folder, book.Held(), book.HeldMore())
		}
	}
}

// A folder of the inbox each look must read, and may not, holds up its library, also
// while nothing waits.
func TestHaltsInboxShut(t *testing.T) {
	testkit.AsUser(t, func(t *testing.T) {
		for dir, only := range map[string]string{".": "", "auto": "", "auto/Audiobooks": novels, "auto/AudioDrama": plays} {
			t.Run(dir, func(t *testing.T) {
				w := newIntake(t)
				w.scanned(t)
				for _, folder := range []string{"auto/Audiobooks", "auto/AudioDrama"} {
					must(t, os.MkdirAll(w.path(folder), 0o755))
				}
				told := func(want bool) {
					t.Helper()
					w.watched(t)
					for _, name := range w.Names() {
						halts, err := w.Halts(name)
						must(t, err)
						if want := want && (only == "" || only == name); (len(halts) == 1) != want || want && !strings.Contains(halts[0].Flaw, "permission denied") {
							t.Errorf("%s: told %q, want %v", name, halts, want)
						}
					}
				}
				told(false)
				testkit.Close(t, w.path(dir))
				told(true)
				must(t, os.Chmod(w.path(dir), 0o755))
				told(false)
			})
		}
	})
}

// The pages ask often: of all waiting books they read only one that waits for the failure.
func TestHaltsReadFewBooks(t *testing.T) {
	w, _ := newAuto(t)
	w.in.Joiner = nil
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	testkit.Audio(t, w.path(newShelf+"Sea/1.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}})
	w.watched(t)
	_, err := w.db.Exec("UPDATE waiting_books SET entry = 'unread' WHERE folder = ?", newShelf+"Sea")
	must(t, err)
	if _, err := w.in.Waiting.All(); err == nil {
		t.Fatal("no use: all can be read")
	}
	if got := w.halted(t); len(got) != 1 || got[0] != model.HeldRetry {
		t.Errorf("told %q", got)
	}
}
