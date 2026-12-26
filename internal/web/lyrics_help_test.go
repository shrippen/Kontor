package web_test

import (
	"context"
	"database/sql"
	"html"
	"io"
	"net/http"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/jobs"
	"kontor/internal/services/lyrics"
)

// bare starts the albums of a test whose one track, "Harbour", has no lyrics
// and gets a sure text.
const bare = "Bare/"

// lyricsOf is the lyrics service of a test's server, its queue served. Its one
// source knows a text for "Harbour" alone, without album and length.
func lyricsOf(t *testing.T, d *sql.DB, folders files.Folders, changes *change.Service) *lyrics.Service {
	t.Helper()
	queue, sweeps := runQueue(t), runQueue(t)
	return lyrics.New(lyrics.Parts{Albums: repos.NewAlbums(d), Store: repos.NewLyrics(d), Changes: changes, Folders: folders,
		Queue: queue, Sweeps: sweeps, Songs: func() lyrics.Songs { return oneSong{} }, Mode: lyrics.Writable})
}

// runQueue is a queue that runs until the test ends.
func runQueue(t *testing.T) *jobs.Queue {
	t.Helper()
	queue := jobs.New()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); queue.Serve(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return queue
}

type oneSong struct{}

func (oneSong) Each(ctx context.Context, q model.LyricQuery, see func(model.Lyric) bool) error {
	switch {
	case q.Album == bare+"Slow": // a source that does not answer until the search is stopped
		<-ctx.Done()
		return ctx.Err()
	case q.Title == "Harbour" && strings.HasPrefix(q.Album, bare):
		see(model.Lyric{Source: model.SourceLRCLIB, Text: "[00:01.00]sure words", Album: q.Album, Length: q.Length})
	case q.Title == "Harbour":
		see(model.Lyric{Source: model.SourceGenius, Text: "[00:01.00]found words"})
	}
	return nil
}

func (oneSong) Down() []model.LyricSource { return nil }

// replied sends a request and returns what came back.
func replied(t *testing.T, req *http.Request) (int, string) {
	t.Helper()
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, html.UnescapeString(string(body))
}
