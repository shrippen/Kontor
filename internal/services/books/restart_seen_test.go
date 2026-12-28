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
	if err := joins.Err(askLane, fogFolder); !errors.Is(err, ErrChanged) {
		t.Errorf("told %v", err)
	}
}

// The original of the name is another one when the program is back: the click
// on the old one does not retire it.
func TestRetireOfAnotherOriginal(t *testing.T) {
	s, _, backup, _, _ := retiring(t)
	journal := repos.NewJobs(testkit.Database(t))
	start := func() *jobs.Queue {
		queue := jobs.New()
		queue.Keep("fixes", journal)
		s.UseInbox(Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
		return queue
	}
	queue := start()
	unbegun(t, queue, func() error { return s.AskRetire("Sea", shownFor("Sea")) })

	noise(t, filepath.Join(backup, "Sea/1.mp3.new.mp3"), "8", "8", "-metadata", "album=Sea")
	must(t, os.Rename(filepath.Join(backup, "Sea/1.mp3.new.mp3"), filepath.Join(backup, "Sea/1.mp3")))
	if err := s.checkOriginals(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Retirable("Sea"); err != nil { // it may go, but was not clicked
		t.Fatal(err)
	}

	queue = start()
	resumed(t, queue)
	if _, err := os.Stat(filepath.Join(backup, "Sea")); err != nil {
		t.Error("the new original was retired", err)
	}
	if err := queue.Err(askRetire, "Sea"); !errors.Is(err, errDiffers) {
		t.Errorf("told %v", err)
	}
}
