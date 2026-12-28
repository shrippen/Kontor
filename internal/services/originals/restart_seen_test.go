package originals

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/repos"
	"kontor/internal/services/books"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// The original of the name is another one when the program is back: the click
// on the old one does not retire it.
func TestRetireOfAnotherOriginal(t *testing.T) {
	s, _, backup, _, _ := retiring(t)
	journal := repos.NewJobs(testkit.Database(t))
	start := func() *jobs.Queue {
		queue := jobs.New()
		queue.Keep("fixes", journal)
		s.useInbox(books.Inbox{Fixes: queue, Queue: jobs.New(), Looks: jobs.New()})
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
