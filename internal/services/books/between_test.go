package books

import (
	"context"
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

// killed runs what writes, dies halfway through its second step, starts anew,
// looks once while the change is still open and only then repairs it.
func (w *intake) killed(t *testing.T, answers *shop, run func()) {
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
	must(t, w.changes[novels].Repair())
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
