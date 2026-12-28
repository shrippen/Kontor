package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/bookcare"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// A library of audiobooks is not read while a run puts its books right, and is
// read once that run is over.
func TestRescanAfterRun(t *testing.T) {
	_, library := oneOfEach(t)
	kontor(t, "adopt", booksName)
	desc := filepath.Join(library[model.RootLibrary], "Bo/Fog/desc.txt")
	if err := os.WriteFile(desc, []byte("K\xe4se"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := opened(t)
	if _, err := a.scanBooks(t.Context(), booksName); err != nil {
		t.Fatal(err)
	}

	// The run waits behind a job that holds the queue.
	held, release := make(chan struct{}), make(chan struct{})
	hold := func(ctx context.Context) error {
		close(held)
		select {
		case <-release:
		case <-ctx.Done():
		}
		return nil
	}
	if err := a.fixes.Add(jobs.Job{Kind: "test", Run: hold}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan struct{})
	go func() { a.workBooks(ctx); close(served) }()
	defer func() { cancel(); <-served; a.running.Wait() }()
	<-held
	fixes, _, _, err := a.care.Texts(booksName)
	if err != nil || len(fixes) != 1 {
		t.Fatal(fixes, err)
	}
	if err := a.care.AskTexts(booksName, []bookcare.Pick{fixes[0].Pick}); err != nil {
		t.Fatal(err)
	}

	// Only a scan can bring this book into the catalogue.
	testkit.Audio(t, filepath.Join(library[model.RootLibrary], "Cy/Sea/Sea.m4b"), model.Tags{"ALBUM": {"Sea"}})
	read := func() bool {
		cards, err := a.books.Cards(booksName)
		if err != nil {
			t.Fatal(err)
		}
		return len(cards) == 2
	}
	a.followMusic(ctx)()
	time.Sleep(stillRuns)
	if read() {
		t.Fatal("read while the run goes on")
	}

	close(release)
	waitFor(t, "the scan", read)
	if now, err := a.care.Fixing(booksName); err != nil || now.Running || now.Done != 1 {
		t.Errorf("read before the run was over: %+v %v", now, err)
	}
}
