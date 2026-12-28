package books

import (
	"context"
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

const fogPreview = "preview/Audiobooks/Fog"

// inAuto lays an auto into the inbox, without which nothing of it is looked at.
func (w intake) inAuto(t *testing.T) {
	t.Helper()
	must(t, os.MkdirAll(w.path(model.LaneAuto), 0o755))
}

// A book that would be sure in auto stays in preview, and Audible is not asked
// about it. The owner takes it in after a preview, and takes that back.
func TestPreviewLaneWaits(t *testing.T) {
	w, answers := newAuto(t)
	w.inAuto(t)
	testkit.Audio(t, w.path(fogPreview+"/a.m4b"), sureTags())
	inbox := w.tree(t, novels, model.RootInbox)
	w.watched(t)
	w.watched(t)

	found := w.arrival(t, fogPreview)
	if found.Lane != model.LanePreview || found.Held() != "" || found.Change != nil || found.Stage() != model.StageYours {
		t.Errorf("%q, held %q, %v", found.Lane, found.Held(), found.Change)
	}
	if w.onShelf(t) != "" || len(answers.asked) != 0 || !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) {
		t.Errorf("taken %q, asked %q", w.onShelf(t), answers.asked)
	}

	w.stored(t, w.planned(t, fogPreview, fogBook))
	if got := w.onShelf(t); !strings.Contains(got, fogShelf+"/Fog.m4b") {
		t.Errorf("in the library: %s", got)
	}
	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := w.tree(t, novels, model.RootInbox); !maps.Equal(got, inbox) {
		t.Errorf("after undo: %v", got)
	}
}

// Neither is a book taken in by itself if its job was queued for it.
func TestPreviewLaneNeverSure(t *testing.T) {
	w, answers := newAuto(t)
	w.inAuto(t)
	testkit.Audio(t, w.path(fogPreview+"/a.m4b"), sureTags())
	w.watched(t)
	must(t, w.note(fogPreview, func(auto *model.BookAuto) {
		auto.ASIN, auto.Shop, auto.Length = "B000000001", "uk", answers.book.Length
	}))
	if _, err := w.stillSure(fogPreview); !errors.Is(err, errHeld) {
		t.Errorf("sure: %v", err)
	}
}

// Loose files in the folder of the library are no book, in preview too.
func TestPreviewLaneLoose(t *testing.T) {
	w := newIntake(t)
	w.inAuto(t)
	testkit.Audio(t, w.path("preview/Audiobooks/a.mp3"), nil)
	testkit.Audio(t, w.path("preview/Music - Album/a.mp3"), nil)
	w.pass(t)
	all, err := w.Arrivals()
	if err != nil || len(all) != 1 || all[0].Folder != "preview/Audiobooks" || all[0].Problem != model.BookLoose {
		t.Fatalf("%+v %v", all, err)
	}
	if err := w.AskLane("preview/Audiobooks", model.LaneAuto); !errors.Is(err, ErrProblem) {
		t.Error(err)
	}
}

// A book goes to the other lane with all its files and what the owner entered.
func TestLaneMove(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	before := w.tree(t, novels, model.RootInbox)
	must(t, w.Save(fogFolder, typed(fogBook)))

	if to, err := w.ShowLane(fogFolder, model.LanePreview); err != nil || to != fogPreview {
		t.Fatal(to, err)
	}
	must(t, w.AskLane(fogFolder, model.LanePreview))
	w.idle(t)
	if _, err := w.Arrival(fogFolder); !errors.Is(err, ErrNoBook) {
		found, _ := w.Arrival(fogFolder)
		t.Fatalf("still in auto: %v, %v", err, found.Failed)
	}
	moved := map[string]string{}
	for name, sum := range before {
		moved[strings.Replace(name, "auto/", "preview/", 1)] = sum
	}
	files := func(tree map[string]string) []string {
		var out []string
		for name, sum := range tree {
			if sum != "" && !strings.HasSuffix(name, "/") {
				out = append(out, name+" "+sum)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := w.tree(t, novels, model.RootInbox); !slices.Equal(files(got), files(moved)) {
		t.Errorf("%v", got)
	}
	w.pass(t)
	if got := w.arrival(t, fogPreview); got.Wanted().Title != fogBook.Title || got.Wanted().ASIN != fogBook.ASIN || got.Lane != model.LanePreview {
		t.Errorf("%+v", got.Wanted())
	}

	// Back by the history, as any change.
	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 || all[0].Kind != model.ChangeShelve {
		t.Fatal(all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := w.tree(t, novels, model.RootInbox); !slices.Equal(files(got), files(before)) {
		t.Errorf("after undo: %v", got)
	}
}

// Nothing moves what the page did not show, to a place that is taken, to
// another lane than the other one, or while read-only.
func TestLaneMoveRefused(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)

	for _, lane := range []string{model.LaneAuto, "bootleg", ""} {
		if err := w.AskLane(fogFolder, lane); !errors.Is(err, ErrLane) {
			t.Error(lane, err)
		}
	}

	testkit.Audio(t, w.path(fogPreview+"/CD1/2.mp3"), nil)
	inbox := w.tree(t, novels, model.RootInbox)
	must(t, w.AskLane(fogFolder, model.LanePreview))
	w.idle(t)
	if got := w.arrival(t, fogFolder); got.Failed == nil || !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) {
		t.Errorf("taken place: %v", got.Failed)
	}

	testkit.Audio(t, w.path("auto/Audiobooks/Sea/a.mp3"), nil)
	w.pass(t)
	testkit.Audio(t, w.path("auto/Audiobooks/Sea/b.mp3"), nil)
	inbox = w.tree(t, novels, model.RootInbox)
	must(t, w.AskLane("auto/Audiobooks/Sea", model.LanePreview))
	w.idle(t)
	if got := w.arrival(t, "auto/Audiobooks/Sea"); !errors.Is(got.Failed, ErrChanged) || !maps.Equal(w.tree(t, novels, model.RootInbox), inbox) {
		t.Errorf("changed: %v", got.Failed)
	}
}

func TestLaneMoveReadOnly(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.in.Queue = jobs.New() // never served
	if err := w.AskLane(fogFolder, model.LanePreview); !errors.Is(err, ErrReadOnly) {
		t.Error(err)
	}
}

// What the owner entered comes back with a move that is taken back, and goes
// along if the program ends right after the files were moved.
func TestLaneDraftStays(t *testing.T) {
	entered := func(w intake, folder string) {
		t.Helper()
		w.pass(t)
		if got := w.arrival(t, folder).Wanted(); got.Title != fogBook.Title || got.ASIN != fogBook.ASIN {
			t.Errorf("%s: %q %q", folder, got.Title, got.ASIN)
		}
	}

	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	must(t, w.Save(fogFolder, typed(fogBook)))
	must(t, w.AskLane(fogFolder, model.LanePreview))
	w.idle(t)
	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	entered(w, fogFolder)

	// The change alone, as after an end between moving and noting it.
	book, err := w.in.Waiting.Get(fogFolder)
	must(t, err)
	lib, err := w.Service.shelf(book.Library)
	must(t, err)
	b := build{s: w.Service, lib: lib, book: book}
	must(t, b.hash(context.Background()))
	planned, err := plan.Shelve(fogFolder, b.held, model.Place{Root: model.RootInbox, Rel: fogPreview})
	must(t, err)
	planned, err = lib.Changes.Preview(planned, model.OriginOwner)
	must(t, err)
	must(t, lib.Changes.Apply(planned.ID))
	entered(w, fogPreview)
}

// A move within the inbox, and its undo, is no change of the library: the books
// there, moved or added since, are taken in by themselves without a scan.
func TestLaneMoveKeepsRead(t *testing.T) {
	for _, moved := range []string{fogPreview, "preview/Audiobooks/Sea"} {
		w, _ := newAuto(t)
		w.inAuto(t)
		tags := sureTags()
		if moved != fogPreview {
			tags = model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bob"}}
		}
		testkit.Audio(t, w.path(moved+"/a.m4b"), tags)
		w.watched(t)
		must(t, w.AskLane(moved, model.LaneAuto))
		w.idle(t)
		if moved != fogPreview {
			testkit.Audio(t, w.path(fogFolder+"/a.m4b"), sureTags())
		}

		w.watched(t)
		w.watched(t)
		if got := w.onShelf(t); !strings.Contains(got, "Ann Lee/Fog/Fog.m4b") {
			t.Errorf("%s moved, not taken in: %q", moved, got)
		}
	}

	w := newIntake(t)
	w.fog(t)
	w.scanned(t)
	w.pass(t)
	must(t, w.AskLane(fogFolder, model.LanePreview))
	w.idle(t)
	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	if is, err := w.shelves[novels].unread(); err != nil || is {
		t.Errorf("unread after the move and its undo: %v %v", is, err)
	}
}
