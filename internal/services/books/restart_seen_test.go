package books

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// Another book takes the name before the program is back: the move to the
// other lane is not done to it.
func TestLaneOfAnotherBook(t *testing.T) {
	w := newIntake(t)
	w.fog(t)
	w.pass(t)
	lane := w.arrival(t, fogFolder).OtherLane()

	joins, _ := w.keeping(t)
	unbegun(t, joins, func() error { return w.AskLane(fogFolder, lane) })

	w.restart(t)
	must(t, os.RemoveAll(w.path(fogFolder)))
	testkit.Audio(t, w.path(fogFolder+"/sea.mp3"), model.Tags{"ALBUM": {"Sea"}, "ARTIST": {"Bo"}})
	w.pass(t)
	joins, _ = w.keeping(t)
	resumed(t, joins)
	if _, err := os.Stat(w.path(fogFolder + "/sea.mp3")); err != nil {
		t.Errorf("the new book was moved: %v", err)
	}
	if err := joins.Err(askLane, fogFolder); !errors.Is(err, errChanged) {
		t.Errorf("told %v", err)
	}
}

// The original of the name is another one when the program is back: the click
// on the old one does not retire it.
func TestRetireOfAnotherOriginal(t *testing.T) {
	w := many(t)
	journal := repos.NewJobs(testkit.Database(t))
	start := func() *jobs.Queue {
		queue := jobs.New()
		queue.Keep("fixes", journal)
		w.s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
		w.care = NewCare(w.s)
		return queue
	}
	shown := w.picks(t, "Sea")[0].Book
	queue := start()
	unbegun(t, queue, func() error { return w.s.AskRetire("Sea", shown) })

	noise(t, filepath.Join(w.backup, "Sea/1.mp3.new.mp3"), "8", "8", "-metadata", "album=Sea")
	must(t, os.Rename(filepath.Join(w.backup, "Sea/1.mp3.new.mp3"), filepath.Join(w.backup, "Sea/1.mp3")))
	w.read(t)
	if err := w.s.checkOriginals(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.picks(t, "Sea") // it may go, but was not clicked

	queue = start()
	resumed(t, queue)
	if !w.there("Sea") {
		t.Error("the new original was retired")
	}
	if err := queue.Err(askRetire, "Sea"); !errors.Is(err, errDiffers) {
		t.Errorf("told %v", err)
	}
}
