package books

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"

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

// The full disk that could not be kept with the book is told all the same.
func TestHaltsUnkept(t *testing.T) {
	w := newIntake(t)
	w.scanned(t)
	testkit.Audio(t, w.path(fogFolder+"/1.mp3"), sureTags())
	w.in.unkept.Store(&unkept{plays, model.BookTry{Stop: w.in.now().Add(askPause), Flaw: "full"}})
	if got := w.halted(t); len(got) != 1 || got[0] != model.HeldRetry {
		t.Errorf("told %q", got)
	}
}
