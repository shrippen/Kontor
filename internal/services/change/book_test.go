package change_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/testkit"
)

const (
	bookFrom   = "auto/Audiobooks/Fog"
	bookFolder = "Ann Lee/2020 - Fog {Bob Ray}"
	bookFile   = bookFolder + "/Fog.m4b"
)

// joinedBook is the m4b ffmpeg made of the files of a book, readyBook one
// that was finished in the inbox.
var (
	joinedBook = model.Place{Root: model.RootWork, Rel: "7/book.m4b"}
	readyBook  = model.Place{Root: model.RootInbox, Rel: bookFrom + "/old name.m4b"}
	bookPlaces = map[string]model.Place{"joined": joinedBook, "ready": readyBook}
)

var fog = model.Book{Title: "Fog", Subtitle: "A Novel", Publisher: "House", Authors: []string{"Ann Lee"}, Narrators: []string{"Bob Ray"}, Date: "2020-05-01", Description: "It is dark.\n\nVery."}

// newShelf is a library of books with a work folder that is not there yet,
// beside a music library.
func newShelf(t *testing.T) world {
	t.Helper()
	w := newWorld(t).withBooks(t)
	w.folders[model.RootWork] = filepath.Join(t.TempDir(), "work")
	return w
}

// bookOf lays the files of a book into the inbox, its m4b where ready says,
// and plans it; not stored.
func (w world) bookOf(t *testing.T, ready model.Place) model.Change {
	t.Helper()
	return w.bookWith(t, ready, func(string) {})
}

// bookWith is bookOf, with the m4b altered before the book is planned.
func (w world) bookWith(t *testing.T, ready model.Place, alter func(path string)) model.Change {
	t.Helper()
	inbox := model.Place{Root: model.RootInbox, Rel: bookFrom}
	for _, name := range []string{"CD1/01.mp3", "CD2/01.mp3"} {
		testkit.Audio(t, filepath.Join(w.path(inbox), name), model.Tags{"TITLE": {name}})
	}
	for _, name := range []string{"cover.jpg", "desc.txt", ".hidden", "CD2/.DS_Store", "CD2/Scans/back.PNG", "Bonus/map.pdf"} {
		w.write(t, bookFrom+"/"+name, name)
	}
	testkit.Audio(t, w.path(ready), model.Tags{"TITLE": {"part"}, "SERIES": {"Old"}, "MOOD": {"mine"}})
	alter(w.path(ready))

	at := model.Place{Root: ready.Root, Rel: path.Dir(ready.Rel)}
	found, err := scan.Folder(w.folders, at)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(found.Tracks, func(track model.Track) bool { return track.Place == ready })
	from := plan.BookFiles{Track: found.Tracks[i], Sum: w.sum(t, ready), Path: bookFile, Folder: bookFrom}
	names, err := scan.Names(w.folders, inbox)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		from.Held = append(from.Held, plan.Held{Name: name, Sum: w.sum(t, model.Place{Root: model.RootInbox, Rel: bookFrom + "/" + name})})
	}
	cover := model.Place{Root: model.RootInbox, Rel: bookFrom + "/cover.jpg"}
	from.Sides = []plan.Side{{From: cover, Sum: w.sum(t, cover), Path: bookFolder + "/cover.jpg"}}

	planned, err := plan.Book(fog, from, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

func (w world) plannedBook(t *testing.T, ready model.Place) model.Change {
	t.Helper()
	planned, err := w.good().Preview(w.bookOf(t, ready), model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	return planned
}

// work is the tree of the work folder; empty when it is not there.
func (w world) work(t *testing.T) map[string]string {
	t.Helper()
	if _, err := os.Stat(w.folders[model.RootWork]); err != nil {
		return nil
	}
	return testkit.Tree(t, w.folders[model.RootWork])
}

// checkBook makes sure the book came in as a whole and its folder left the
// inbox: every file lies in the trash, byte for byte.
func (w world) checkBook(t *testing.T, what string, before snapshot) {
	t.Helper()
	library := below(w.library(t), w.folders[model.RootLibrary])
	want := []string{"", "/Ann Lee", "/" + bookFolder, "/" + bookFile, "/" + bookFolder + "/cover.jpg", "/" + bookFolder + "/desc.txt", "/" + bookFolder + "/reader.txt"}
	if got := slices.Sorted(maps.Keys(library)); !slices.Equal(got, slices.Sorted(slices.Values(want))) {
		t.Errorf("%s: library %q", what, got)
	}
	tags, err := scan.Tags(w.path(model.Place{Root: model.RootLibrary, Rel: bookFile}))
	if err != nil || tags["ALBUM"][0] != "Fog" || tags["COMPOSER"][0] != "Bob Ray" || tags["DATE"][0] != "2020" || tags["MOOD"][0] != "mine" || len(tags["SERIES"]) != 0 ||
		plan.ReadBook(tags).Subtitle != "A Novel" || plan.ReadBook(tags).Publisher != "House" {
		t.Errorf("%s: tags %v %v", what, tags, err)
	}

	trash := below(testkit.Tree(t, w.folders[model.RootTrash]), w.folders[model.RootTrash])
	stamp := path.Dir(plan.InTrash("x", replaceTime).Rel)
	for name, sum := range before.inbox {
		if name != "" && trash["/"+stamp+name] != sum {
			t.Errorf("%s: %s is not in the trash", what, name)
		}
	}
	if left := w.inbox(t); len(left) != 2 { // the inbox and the lane
		t.Errorf("%s: left in the inbox: %v", what, left)
	}
}

// Of a book joined from several files, and of one that was an m4b already,
// every original goes to the trash. Undo brings them back, without the work
// folder.
func TestBookAndUndo(t *testing.T) {
	for name, ready := range bookPlaces {
		w := newShelf(t)
		planned := w.plannedBook(t, ready)
		before, work := w.snapshot(t), w.work(t)
		if err := w.good().Apply(planned.ID); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		w.checkBook(t, name, before)
		if got := w.work(t); !maps.Equal(got, work) {
			t.Errorf("%s: work folder %v", name, got)
		}

		// Imported, the folder is free for the next book of its name.
		if id, state, err := w.good().Tried(bookFrom); id != 0 || err != nil {
			t.Errorf("%s: folder held by %d %s %v", name, id, state, err)
		}

		if err := os.RemoveAll(w.folders[model.RootWork]); err != nil {
			t.Fatal(err)
		}
		if _, err := w.good().Undo(planned.ID); err != nil {
			t.Fatalf("%s: undo: %v", name, err)
		}
		if got := w.snapshot(t); !got.equal(before) {
			t.Errorf("%s: after undo: %v", name, got)
		}
		if id, state, err := w.good().Tried(bookFrom); id != planned.ID || state != model.StateUndone || err != nil {
			t.Errorf("%s: after undo held by %d %s %v", name, id, state, err)
		}
	}
}

// An error at any step takes the book back; a crash there is repaired. The
// undo keeps the same promises.
func TestBookEveryStep(t *testing.T) {
	for name, ready := range bookPlaces {
		for _, how := range append([]testkit.FailHow{testkit.FailError}, crashes...) {
			for at, steps := 0, 1; at < steps; at++ {
				what := fmt.Sprintf("%s, how %d at %d", name, how, at)
				w := newShelf(t)
				planned := w.plannedBook(t, ready)
				steps = len(planned.Steps)
				before, work := w.snapshot(t), w.work(t)

				if how == testkit.FailError {
					if err := w.service(w.failing(at, how, nil)).Apply(planned.ID); !errors.Is(err, testkit.ErrFail) {
						t.Errorf("%s: %v", what, err)
					}
					if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateFailed {
						t.Errorf("%s: %s %v", what, w.state(t, planned.ID), got)
					}
					continue
				}

				crash(t, func() { _ = w.service(w.failing(at, how, nil)).Apply(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: %v", what, err)
				}
				w.checkBook(t, what, before)

				crash(t, func() { _, _ = w.service(w.failing(at, how, nil)).Undo(planned.ID) })
				if err := w.good().Repair(); err != nil {
					t.Fatalf("%s: undo: %v", what, err)
				}
				if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateUndone {
					t.Errorf("%s: after undo: %s %v", what, w.state(t, planned.ID), got)
				}
				if got := w.work(t); !maps.Equal(got, work) {
					t.Errorf("%s: work folder %v", what, got)
				}
			}
		}
	}
}

// spoiled are the ways the joined file is not what the change saw.
var spoiled = map[string]func(w world) error{
	"gone":        func(w world) error { return os.Remove(w.path(joinedBook)) },
	"folder gone": func(w world) error { return os.RemoveAll(w.folders[model.RootWork]) },
	"changed": func(w world) error {
		data, err := os.ReadFile(w.path(joinedBook))
		if err != nil {
			return err
		}
		return os.WriteFile(w.path(joinedBook), data[:len(data)-50], 0o644)
	},
}

// Without its joined file a preview is not carried out.
func TestBookNeedsItsFile(t *testing.T) {
	for name, spoil := range spoiled {
		w := newShelf(t)
		planned := w.plannedBook(t, joinedBook)
		before := w.snapshot(t)
		if err := spoil(w); err != nil {
			t.Fatal(err)
		}
		if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) || !strings.Contains(err.Error(), joinedBook.String()) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StatePlanned {
			t.Errorf("%s: %s %v", name, w.state(t, planned.ID), got)
		}
	}
}

// The joined file is gone after a crash. Before the book was copied all is as
// before; once the log knows the copy, the change is finished without it.
func TestBookRepairWithoutFile(t *testing.T) {
	for name, spoil := range spoiled {
		for at := range 3 {
			w := newShelf(t)
			planned := w.plannedBook(t, joinedBook)
			before := w.snapshot(t)
			crash(t, func() { _ = w.service(w.failing(at, testkit.FailCrashBefore, nil)).Apply(planned.ID) })
			if err := spoil(w); err != nil {
				t.Fatal(err)
			}

			what := fmt.Sprintf("%s at %d", name, at)
			err := w.good().Repair()
			if at > 0 {
				if err != nil {
					t.Errorf("%s: %v", what, err)
				}
				w.checkBook(t, what, before)
				continue
			}
			if got := w.snapshot(t); !errors.Is(err, change.ErrChanged) || !got.equal(before) || w.state(t, planned.ID) != model.StateFailed {
				t.Errorf("%s: %v, %s %v", what, err, w.state(t, planned.ID), got)
			}
		}
	}
}

// The copy landed, the log does not know it, and the joined file is gone:
// nobody can tell whose the m4b is. The originals stay in the inbox, and the
// change waits for the owner.
func TestBookStuckWithoutFile(t *testing.T) {
	for name, spoil := range spoiled {
		w := newShelf(t)
		planned := w.plannedBook(t, joinedBook)
		before := w.snapshot(t)
		crash(t, func() { _ = w.service(w.failing(0, testkit.FailCrashAfter, nil)).Apply(planned.ID) })
		if err := spoil(w); err != nil {
			t.Fatal(err)
		}

		if err := w.good().Repair(); !errors.Is(err, change.ErrChanged) {
			t.Errorf("%s: %v", name, err)
		}
		if got := w.inbox(t); !maps.Equal(got, before.inbox) || w.state(t, planned.ID) != model.StateStuck {
			t.Errorf("%s: %s %v", name, w.state(t, planned.ID), got)
		}
		if err := os.RemoveAll(filepath.Join(w.folders[model.RootLibrary], "Ann Lee")); err != nil {
			t.Fatal(err)
		}
		if err := w.good().Retry(planned.ID); err != nil {
			t.Errorf("%s: retry: %v", name, err)
		}
		if got := w.snapshot(t); !got.equal(before) || w.state(t, planned.ID) != model.StateFailed {
			t.Errorf("%s: after retry: %s %v", name, w.state(t, planned.ID), got)
		}
	}
}

// A file that came into the folder since would be missing in the book, one
// that a plan forgot would stay behind unseen.
func TestBookWantsWholeFolder(t *testing.T) {
	for _, late := range []string{"CD3/01.mp3", "CD2/.late"} {
		w := newShelf(t)
		planned := w.plannedBook(t, joinedBook)
		w.write(t, bookFrom+"/"+late, "late")
		before := w.snapshot(t)
		if err := w.good().Apply(planned.ID); !errors.Is(err, change.ErrChanged) {
			t.Errorf("apply with %s: %v", late, err)
		}
		if _, err := w.good().Preview(planned, model.OriginOwner); !errors.Is(err, change.ErrChanged) {
			t.Errorf("preview with %s: %v", late, err)
		}
		if got := w.snapshot(t); !got.equal(before) {
			t.Errorf("%s: %v", late, got)
		}
	}
}

// A finished m4b alone, or with its cover, holds all its folder had at the
// preview: a second part that came since is noticed all the same. An album of
// the music comes in without it, as ever.
func TestReadyBookWantsWholeFolder(t *testing.T) {
	const lateFile = bookFrom + "/part 2.m4b"
	for name, others := range map[string][]string{"m4b alone": nil, "m4b and cover": {"cover.jpg"}} {
		shelf := newShelf(t)
		for _, w := range []world{shelf, newWorld(t)} {
			testkit.Audio(t, w.path(readyBook), model.Tags{"TITLE": {"part"}})
			from := plan.BookFiles{Track: model.Track{Place: readyBook}, Sum: w.sum(t, readyBook), Path: bookFile, Folder: bookFrom,
				Held: []plan.Held{{Name: path.Base(readyBook.Rel), Sum: w.sum(t, readyBook)}}}
			for _, other := range others {
				w.write(t, bookFrom+"/"+other, other)
				place := model.Place{Root: model.RootInbox, Rel: bookFrom + "/" + other}
				from.Held = append(from.Held, plan.Held{Name: other, Sum: w.sum(t, place)})
				from.Sides = append(from.Sides, plan.Side{From: place, Sum: w.sum(t, place), Path: bookFolder + "/" + other})
			}
			book, err := plan.Book(fog, from, replaceTime)
			if err != nil {
				t.Fatal(err)
			}
			planned, err := w.good().Preview(book, model.OriginOwner)
			if err != nil {
				t.Fatalf("%s, library %q: %v", name, w.of, err)
			}

			w.write(t, lateFile, "late")
			before := w.snapshot(t)
			err = w.good().Apply(planned.ID)
			if w.of == model.MusicLibrary {
				if err != nil || len(w.inbox(t)) != 5 { // the inbox, three folders, the late file
					t.Errorf("%s: music: %v %v", name, err, w.inbox(t))
				}
				continue
			}
			if got := w.snapshot(t); !errors.Is(err, change.ErrChanged) || !got.equal(before) || w.state(t, planned.ID) != model.StatePlanned {
				t.Errorf("%s: %v, state %s", name, err, w.state(t, planned.ID))
			}
		}
	}
}

// An old preview of a book, for another folder, is not carried out after a later
// one was, though the joined file and the same originals are there again.
func TestBookOnce(t *testing.T) {
	w := newShelf(t)
	other := w.bookOf(t, joinedBook)
	const otherFolder = "Ann Lee/Fog"
	other.Folder = otherFolder
	for i, step := range other.Steps {
		if step.To.Root == model.RootLibrary {
			other.Steps[i].To.Rel = otherFolder + "/" + path.Base(step.To.Rel)
		}
		if step.From.Root == model.RootLibrary {
			other.Steps[i].From = other.Steps[i].To
		}
	}
	old, err := w.good().Preview(other, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(w.plannedBook(t, joinedBook).ID); err != nil {
		t.Fatal(err)
	}

	again := w.bookOf(t, joinedBook)
	if _, err := w.good().Preview(again, model.OriginOwner); !errors.Is(err, change.ErrTaken) {
		t.Errorf("folder taken: %v", err)
	}
	// Free the places in the trash: only the import itself is in the way.
	if err := os.Rename(filepath.Join(w.folders[model.RootTrash], path.Dir(plan.InTrash("x", replaceTime).Rel)), filepath.Join(w.folders[model.RootTrash], "away")); err != nil {
		t.Fatal(err)
	}
	if err := w.good().Apply(old.ID); !errors.Is(err, change.ErrImported) {
		t.Errorf("old preview: %v", err)
	}
}

// The music knows no work folder.
func TestMusicTakesNothingFromWork(t *testing.T) {
	w := newShelf(t)
	planned := w.bookOf(t, joinedBook)
	delete(w.folders, model.RootWork)
	if _, err := w.good().Preview(planned, model.OriginOwner); err == nil {
		t.Error("planned")
	}
	if _, err := apply.New(w.folders, apply.Writable).Sum(joinedBook); err == nil {
		t.Error("read")
	}
}

// A book whose m4b the writing would refuse has no preview: nothing is stored.
func TestPreviewUnfitBook(t *testing.T) {
	w := newShelf(t)
	planned := w.bookOf(t, readyBook)
	file := w.path(readyBook)
	testkit.Audio(t, file, model.Tags{"MOODA": {"a"}, "MOODB": {"b"}})
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// TagLib would make one of two items of one name.
	if err := os.WriteFile(file, []byte(strings.Replace(string(data), "MOODB", "MOODA", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := range planned.Steps {
		if planned.Steps[i].From == readyBook {
			planned.Steps[i].FromSum = w.sum(t, readyBook)
		}
	}

	var unfit *change.UnfitError
	if _, err := w.good().Preview(planned, model.OriginOwner); !errors.As(err, &unfit) {
		t.Errorf("got %v, want an UnfitError", err)
	}
	if list, err := w.good().List(10); err != nil || len(list) != 0 {
		t.Errorf("stored %v, %v", list, err)
	}
}

// The joined file of a book is needed until its import is over, whichever
// library asks; a stuck one still needs it, a ready m4b lies elsewhere.
func TestJoinedNeeded(t *testing.T) {
	w := newShelf(t)
	planned := w.plannedBook(t, joinedBook)
	other := newShelf(t)
	other.plannedBook(t, readyBook)
	if got, err := other.good().Joined(); err != nil || len(got) != 0 {
		t.Errorf("a ready m4b: %q, %v", got, err)
	}

	need := func(when string, want ...string) {
		t.Helper()
		if got, err := w.good().Joined(); err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %q, %v, want %q", when, got, err, want)
		}
	}
	for _, state := range []model.ChangeState{model.StateRunning, model.StateReverting, model.StateStuck} {
		if err := repos.NewChanges(w.db).Of(w.of).SetState(planned.ID, state, ""); err != nil {
			t.Fatal(err)
		}
		need(string(state), joinedBook.Rel)
	}
	for _, state := range []model.ChangeState{model.StateApplied, model.StateFailed, model.StateUndone} {
		if err := repos.NewChanges(w.db).Of(w.of).SetState(planned.ID, state, ""); err != nil {
			t.Fatal(err)
		}
		need(string(state))
	}
}

// Another name of subtitle or publisher that says something else stays in the
// m4b that is taken in; undo gives the same tree.
func TestBookKeepsLabel(t *testing.T) {
	w := newShelf(t)
	testkit.Audio(t, w.path(readyBook), model.Tags{"ALBUM": {"Fog"}, "PUBLISHER": {"House"}, "LABEL": {"Another"},
		"SUBTITLE": {"A Novel"}, "TIT3": {"Else"}, "COMMENT": {"Ripped."}})
	found, err := scan.Folder(w.folders, model.Place{Root: model.RootInbox, Rel: bookFrom})
	if err != nil {
		t.Fatal(err)
	}
	from := plan.BookFiles{Track: found.Tracks[0], Sum: w.sum(t, readyBook), Path: bookFile, Folder: bookFrom,
		Held: []plan.Held{{Name: path.Base(readyBook.Rel), Sum: w.sum(t, readyBook)}}, Was: plan.ReadBook(found.Tracks[0].Tags)}
	planned, err := plan.Book(from.Was, from, replaceTime)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := w.good().Preview(planned, model.OriginOwner)
	if err != nil {
		t.Fatal(err)
	}
	before := w.snapshot(t)
	if err := w.good().Apply(stored.ID); err != nil {
		t.Fatal(err)
	}
	tags, err := scan.Tags(w.path(model.Place{Root: model.RootLibrary, Rel: bookFile}))
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"PUBLISHER": "House", "LABEL": "Another", "SUBTITLE": "A Novel", "TIT3": "Else", "COMMENT": "Ripped."} {
		if !slices.Equal(tags[name], []string{want}) {
			t.Errorf("%s = %q, want %q", name, tags[name], want)
		}
	}
	if _, err := w.good().Undo(stored.ID); err != nil {
		t.Fatal(err)
	}
	if got := w.snapshot(t); !got.equal(before) {
		t.Errorf("undone: %v", got)
	}
}
