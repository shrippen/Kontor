package watch

import (
	"context"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/testkit"
)

// endsWhileRead asks for Ann's releases and gives a service whose job ends
// right after the page has run query.
func endsWhileRead(t *testing.T, query string) *Service {
	t.Helper()
	w := newWorld(t)
	w.source.groups[ann] = []model.ReleaseGroup{album("1", today())}
	if err := w.Watch(model.WatchArtist, []model.Artist{{ID: ann, Name: "Ann"}}); err != nil {
		t.Fatal(err)
	}

	queue := jobs.New()
	w.UseJobs(queue)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Serve(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })

	// The asking waits behind a job held open.
	free := make(chan struct{})
	if err := queue.Add(jobs.Job{Kind: "test.hold", Run: func(context.Context) error { <-free; return nil }}); err != nil {
		t.Fatal(err)
	}
	if err := w.AskReleases(ann); err != nil {
		t.Fatal(err)
	}

	d, err := db.Open(w.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	read := testkit.Between(t, d, query, func() {
		close(free)
		for end := time.Now().Add(time.Minute); queue.Busy(runReleases, ann); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Error("it does not end")
				return
			}
		}
	})
	reader := New(repos.NewWatched(read), repos.NewAlbums(d), w.source, w.outbox, w.getter)
	reader.UseJobs(queue)
	return reader
}

// An asking that ends while a page is read still shows there: the page read
// the answers of before its end.
func TestOverviewEndsWhileRead(t *testing.T) {
	reader := endsWhileRead(t, "WHERE asked > 0 AND list")

	page, err := reader.Overview()
	if err != nil {
		t.Fatal(err)
	}
	if one := page.Watched[0]; !one.Asking && one.Lack == LackAnswer {
		t.Errorf("neither asking nor answered: %+v", one)
	}
}

func TestDiscographyEndsWhileRead(t *testing.T) {
	reader := endsWhileRead(t, "FROM discography_asked WHERE artist_id")

	page, err := reader.Discography(ann)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Asking && page.Asked.IsZero() {
		t.Errorf("neither asking nor answered: %+v", page)
	}
}
