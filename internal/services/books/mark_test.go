package books

import (
	"os"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// loseMark gives the inbox a mark Kontor knows and takes it away, as another
// disk has none; back puts it back.
func (w intake) loseMark(t *testing.T) (back func()) {
	t.Helper()
	must(t, repos.NewMark(w.db).Inbox().Set("disk"))
	return func() { write(t, w.path(scan.InboxMarkName), "disk\n") }
}

// stored makes sure no change of the books was made.
func (w intake) untouched(t *testing.T, when string) {
	t.Helper()
	list, err := w.changes[novels].List(5)
	must(t, err)
	if len(list) != 0 {
		t.Errorf("%s: %d changes", when, len(list))
	}
}

// A sure book waits for the inbox without a try against it, and is taken in by
// the next look with the mark back (#395).
func TestAutoInboxUnmarked(t *testing.T) {
	w, _ := newAuto(t)
	for _, name := range []string{"CD1/1.mp3", "CD2/1.mp3"} {
		testkit.Audio(t, w.path(fogFolder+"/"+name), sureTags())
	}
	back := w.loseMark(t)
	w.watched(t)
	w.watched(t)
	w.untouched(t, "away")
	if try := noted(w.arrival(t, fogFolder).WaitingBook).Try; try != (model.BookTry{}) {
		t.Errorf("a try against it: %+v", try)
	}
	if len(w.Refused()) == 0 {
		t.Error("nothing said")
	}

	back()
	w.watched(t)
	if got := w.onShelf(t); got == "" {
		t.Errorf("not taken in: %q", w.arrival(t, fogFolder).Held())
	}
}

// Nor does the owner's preview or move go ahead.
func TestAskInboxUnmarked(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	w.loseMark(t)

	must(t, w.AskPreview(fogFolder, typed(fogBook)))
	w.idle(t)
	w.untouched(t, "preview")
	must(t, w.AskLane(fogFolder, model.LanePreview))
	w.idle(t)
	w.untouched(t, "move")
	if _, err := os.Stat(w.path(fogFolder)); err != nil {
		t.Error(err)
	}
}
