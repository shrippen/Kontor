package lyrics_test

import (
	"context"
	"testing"
	"time"

	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/lyrics"
)

// started is the lyrics as a start of the program has them, with queues that
// keep their jobs in the database.
func (w *world) started(mode lyrics.Mode) (queue, sweeps *jobs.Queue, service *lyrics.Service) {
	journal := repos.NewJobs(w.db)
	queue, sweeps = jobs.New(), jobs.New()
	queue.Keep("words", journal)
	sweeps.Keep("sweeps", journal)
	service = lyrics.New(lyrics.Parts{Albums: w.albums, Store: repos.NewLyrics(w.db), Changes: w.changes, Folders: w.folders,
		Queue: queue, Sweeps: sweeps, Songs: func() lyrics.Songs { return w.songs }, Mode: mode})
	return queue, sweeps, service
}

// held asks while the queue is busy, then ends the program before that runs.
func held(t *testing.T, queue *jobs.Queue, ask func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	began, done := make(chan struct{}), make(chan struct{})
	if err := queue.Add(jobs.Job{Run: func(ctx context.Context) error { close(began); <-ctx.Done(); return nil }}); err != nil {
		t.Fatal(err)
	}
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	<-began
	if err := ask(); err != nil {
		t.Fatal(err)
	}
}

// resumed restores the queue and serves it until nothing waits.
func resumed(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	if err := queue.Restore(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(10 * time.Second); !queue.Serving() || len(queue.List()) > 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the jobs do not end")
		}
	}
}

func (w *world) kept() (n int) {
	w.t.Helper()
	if err := w.db.QueryRow("SELECT count(*) FROM jobs").Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// A search of one album and of many, and the writing of what was found, are
// done after a restart.
func TestLyricsOutliveRestart(t *testing.T) {
	w := newWorld(t, nil)
	w.songs.texts["one"] = "words"

	queue, sweeps, service := w.started(lyrics.Writable)
	held(t, queue, func() error { return service.AskSearch(album, "") })
	held(t, sweeps, func() error { return service.AskSearchMany([]string{album}) })
	queue, sweeps, service = w.started(lyrics.Writable)
	resumed(t, queue)
	resumed(t, sweeps)
	page, err := service.Album(album)
	if err != nil || page.Failed != nil {
		t.Fatal(err, page.Failed)
	}
	if many, err := service.Many(); err != nil || !many.Ran || many.Searched != 1 {
		t.Fatalf("%+v %v", many, err)
	}

	chosen := yes(page, "one.flac")
	if len(chosen) != 1 {
		t.Fatalf("found: %v", chosen)
	}
	held(t, queue, func() error { return service.AskWrite(album, chosen) })

	// Read-only, the write waits for a start that may write.
	queue, _, _ = w.started(lyrics.ReadOnly)
	resumed(t, queue)
	if len(w.files()) != 0 || w.kept() != 1 {
		t.Fatal(w.files(), w.kept())
	}

	queue, _, service = w.started(lyrics.Writable)
	resumed(t, queue)
	if got := w.files(); got["one.lrc"] == "" && got["one.txt"] == "" {
		t.Errorf("nothing written: %v", got)
	}
	if page, err := service.Album(album); err != nil || page.Failed != nil || w.kept() != 0 {
		t.Error(err, page.Failed, w.kept())
	}
}
