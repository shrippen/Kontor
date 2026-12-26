package books

import (
	"context"
	"os"
	"testing"

	"kontor/internal/files/apply"
	"kontor/internal/model"
	"kontor/internal/testkit"
)

// sureIn is a sure book of two files in folder, seen once.
func sureIn(t *testing.T, folder string) (intake, *shop) {
	t.Helper()
	w, answers := newAuto(t)
	w.inAuto(t)
	for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.path(folder+"/"+name), sureTags())
	}
	return w, answers
}

// killed is interrupted, and the change repaired after it.
func (w *intake) killed(t *testing.T, answers *shop, run func()) {
	t.Helper()
	w.interrupted(t, answers, run)
	must(t, w.changes[novels].Repair())
}

// interrupted runs what writes, dies halfway through its second step, starts anew
// and looks once while the change is still open.
func (w *intake) interrupted(t *testing.T, answers *shop, run func()) {
	t.Helper()
	folders := w.folders[novels]
	w.use(novels, &testkit.Failing{Writer: apply.New(folders, apply.Writable), Folders: folders, At: 1, How: testkit.FailCrashHalf})
	w.restart(t)
	w.serve(t, answers)
	// The libraries are read, but no take is queued: run is what writes.
	w.in.auto.taking = true
	for _, name := range w.Names() {
		_, err := w.Scan(context.Background(), name, atOnce)
		must(t, err)
	}
	w.idle(t)
	dies(t, run)

	w.use(novels, apply.New(folders, apply.Writable))
	w.restart(t)
	w.sells(t, answers)
	w.watched(t)
}

// A program that dies while it moves a sure book to auto takes it in by itself
// all the same: a move between the lanes is no try.
func TestLaneMoveKilled(t *testing.T) {
	w, answers := sureIn(t, fogPreview)
	w.watched(t)

	w.killed(t, answers, func() { _ = w.toLane(context.Background(), fogPreview, fogFolder) })
	w.watched(t)
	w.watched(t)

	if w.onShelf(t) == "" {
		t.Errorf("not taken in: held %q", w.arrival(t, fogFolder).Held())
	}
}

// A program that dies while it takes a book in does not do so again by itself,
// also once the owner took that back.
func TestImportKilled(t *testing.T) {
	w, answers := sureIn(t, fogFolder)
	w.pass(t)
	must(t, w.note(fogFolder, func(auto *model.BookAuto) {
		auto.ASIN, auto.Shop, auto.Length = "B000000001", "uk", answers.book.Length
	}))

	w.killed(t, answers, func() { _, _ = w.takeSure(context.Background(), fogFolder) })
	all, err := w.changes[novels].List(5)
	if err != nil || len(all) != 1 || all[0].Kind != model.ChangeImport {
		t.Fatal(all, err)
	}
	if _, err := w.changes[novels].Undo(all[0].ID); err != nil {
		t.Fatal(err)
	}
	w.watched(t)
	w.watched(t)

	if got := w.arrival(t, fogFolder).Held(); got != model.HeldTried || w.onShelf(t) != "" {
		t.Errorf("held %q, on the shelf %q", got, w.onShelf(t))
	}
}

// A change that ends while the books are looked at does not stop the look: the
// book waits for the next one, which comes with the next beat of the watch.
func TestEndedInRound(t *testing.T) {
	w, answers := sureIn(t, fogFolder)
	w.pass(t)
	w.interrupted(t, answers, func() { _ = w.toLane(context.Background(), fogFolder, fogPreview) })

	round, err := w.newRound(w.in.now())
	must(t, err)
	must(t, w.changes[novels].Repair())

	for _, book := range round.waiting {
		if held, _, err := round.held(book); err != nil || held != model.HeldMoving {
			t.Errorf("held %q, %v", held, err)
		}
	}
	if len(round.waiting) != 1 {
		t.Errorf("%d books", len(round.waiting))
	}
}

// How a change ends before the book is moved to auto.
type ending int

const (
	done      ending = iota // it ran through
	takenBack               // and was undone
	cutGoing                // the program died while it ran
	cutComing               // the program died while it was undone
)

// A move between the lanes is never a try, an import always: moved to auto
// afterwards, the book is taken in by itself after the first only.
func TestTriedAfter(t *testing.T) {
	for how, name := range []string{"done", "taken back", "cut going", "cut coming back"} {
		for _, kind := range []model.ChangeKind{model.ChangeShelve, model.ChangeImport} {
			t.Run(string(kind)+" "+name, func(t *testing.T) { triedAfter(t, kind, ending(how)) })
		}
	}
}

func triedAfter(t *testing.T, kind model.ChangeKind, how ending) {
	ctx := context.Background()
	folder := fogPreview
	if kind == model.ChangeImport {
		folder = fogFolder
	}
	w, answers := sureIn(t, folder)
	run := func() { must(t, w.toLane(ctx, fogPreview, fogFolder)) }
	if kind == model.ChangeImport {
		w.pass(t)
		must(t, w.note(fogFolder, func(auto *model.BookAuto) {
			auto.ASIN, auto.Shop, auto.Length = "B000000001", "uk", answers.book.Length
		}))
		run = func() {
			_, err := w.takeSure(ctx, fogFolder)
			must(t, err)
		}
	} else {
		w.watched(t)
	}
	undo := func() {
		all, err := w.changes[novels].List(1)
		if err != nil || len(all) != 1 || all[0].Kind != kind {
			t.Fatal(all, err)
		}
		_, err = w.changes[novels].Undo(all[0].ID)
		must(t, err)
	}

	switch how {
	case done:
		run()
	case takenBack:
		run()
		undo()
		w.watched(t)
	case cutGoing:
		w.killed(t, answers, run)
	case cutComing:
		run()
		w.killed(t, answers, undo)
		w.watched(t)
	}

	// The owner has the files in preview, then moves them to auto.
	imports := w.imports(t)
	switch _, err := os.Stat(w.path(fogFolder)); {
	case err == nil:
		must(t, w.toLane(ctx, fogFolder, fogPreview))
	case kind == model.ChangeImport: // they left with the import: the owner copies them again
		for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
			testkit.Audio(t, w.path(fogPreview+"/"+name), sureTags())
		}
	}
	w.watched(t)
	must(t, w.toLane(ctx, fogPreview, fogFolder))
	w.watched(t)
	w.watched(t)

	want := 0
	if kind == model.ChangeShelve {
		want = 1
	}
	if got := w.imports(t) - imports; got != want {
		t.Errorf("%d imports by itself, want %d: held %q", got, want, w.arrival(t, fogFolder).Held())
	}
}

// imports counts the imports there ever were.
func (w intake) imports(t *testing.T) (n int) {
	t.Helper()
	all, err := w.changes[novels].List(20)
	must(t, err)
	for _, one := range all {
		if one.Kind == model.ChangeImport {
			n++
		}
	}
	return n
}
