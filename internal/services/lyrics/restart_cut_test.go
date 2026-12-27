package lyrics_test

import (
	"context"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/lyrics"
)

// stalled is a source that is asked until the program ends.
type stalled struct {
	lyrics.Songs
	began chan struct{}
}

func (s stalled) Each(ctx context.Context, _ model.LyricQuery, _ func(model.Lyric) bool) error {
	close(s.began)
	<-ctx.Done()
	return ctx.Err()
}

// A search of many albums the end of the program cuts is kept and done after
// the restart.
func TestSearchManyCutGoesOn(t *testing.T) {
	w := newWorld(t, nil)
	source := stalled{began: make(chan struct{})}
	sweeps := jobs.New()
	sweeps.Keep("sweeps", repos.NewJobs(w.db))
	service := lyrics.New(lyrics.Parts{Albums: w.albums, Store: repos.NewLyrics(w.db), Changes: w.changes, Folders: w.folders,
		Queue: jobs.New(), Sweeps: sweeps, Songs: func() lyrics.Songs { return source }, Mode: lyrics.Writable})

	ctx, cut := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { sweeps.Serve(ctx); close(done) }()
	if err := service.AskSearchMany([]string{album}); err != nil {
		t.Fatal(err)
	}
	<-source.began
	cut()
	<-done
	if w.kept() != 1 {
		t.Fatalf("%d jobs kept", w.kept())
	}

	_, sweeps, service = w.started(lyrics.Writable)
	resumed(t, sweeps)
	if many, err := service.Many(); err != nil || many.Searched != 1 || w.kept() != 0 {
		t.Errorf("%+v %v, %d left", many, err, w.kept())
	}
}
