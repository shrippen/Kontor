package web_test

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/albumcare"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Albums are picked one by one or all of the filters (L-07); filters and pages
// keep the pick, and the page says how many there are.
func TestPick(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	var entries []model.Entry
	for i := range 100 {
		year := 1990 + 10*(i%2)
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("A/%03d", i), Artist: "A", Title: fmt.Sprintf("T%03d", i), Year: year}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))
	picked := func() []string {
		t.Helper()
		folders, err := albums.Picked()
		if err != nil {
			t.Fatal(err)
		}
		return folders
	}

	if _, body := get(t, server, "/bibliothek", "de"); strings.Contains(body, `action="/auswahl`) || strings.Contains(body, "bulk-bar") {
		t.Error("buttons without being asked:", body)
	}
	code, at := postLocation(t, server, "/auswahl?auswahl=1&jahrzehnt=1990", url.Values{"album": {"A/000"}, "wie": {"dazu"}, "stelle": {"a-0"}})
	if code != http.StatusSeeOther || at != "/bibliothek?auswahl=1&jahrzehnt=1990#a-0" {
		t.Errorf("after one: %d to %s", code, at)
	}
	postLocation(t, server, "/auswahl?jahrzehnt=2000&auswahl=1", url.Values{"alle": {"dazu"}})
	if got := len(picked()); got != 51 {
		t.Errorf("one and all of a decade: %d, want 51", got)
	}

	// Another filter and another page: the pick stays, and is told.
	for _, address := range []string{"/bibliothek?jahrzehnt=1990", "/bibliothek?auswahl=1&seite=1", "/bibliothek?q=T000"} {
		if _, body := get(t, server, address, "de"); !strings.Contains(body, "51 Alben ausgewählt") {
			t.Errorf("%s does not say the pick:\n%s", address, body)
		}
	}
	if _, body := get(t, server, "/bibliothek?auswahl=1&nur=1&jahrzehnt=1990", "de"); strings.Count(body, `aria-pressed="true"`) != 1 || strings.Contains(body, "T002") {
		t.Error("only the picked:", body)
	}

	postLocation(t, server, "/auswahl?jahrzehnt=2000", url.Values{"alle": {"weg"}})
	if got := picked(); !slices.Equal(got, []string{"A/000"}) {
		t.Errorf("all of a decade dropped: %q", got)
	}
	postLocation(t, server, "/auswahl", url.Values{"album": {"A/000"}, "wie": {"weg"}})
	postLocation(t, server, "/auswahl", url.Values{"album": {"A/001"}, "wie": {"dazu"}})
	postLocation(t, server, "/auswahl", url.Values{"leeren": {"1"}})
	if got := picked(); len(got) != 0 {
		t.Errorf("cleared: %q", got)
	}
}

// An album whose folder is gone is no longer counted.
func TestPickGone(t *testing.T) {
	albums := repos.NewAlbums(testkit.Database(t))
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "A/B"}}}); err != nil {
		t.Fatal(err)
	}
	if err := albums.Pick([]string{"A/B"}); err != nil {
		t.Fatal(err)
	}
	if err := albums.Drop([]string{"A/B"}); err != nil {
		t.Fatal(err)
	}
	if got, err := albums.Picked(); err != nil || len(got) != 0 {
		t.Errorf("a gone album is picked: %q %v", got, err)
	}
}

// The wall of a full collection, all of it picked, answers within the budget,
// and so does picking it.
func TestSpeedPick(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("Artist %d/Album %d", i%900, i), Title: fmt.Sprint(i), Artist: fmt.Sprint(i % 900)},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: model.Tags{"ALBUM": {fmt.Sprint(i)}, "ARTIST": {"Ann"}}}}}})
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	lib := library.New(albums, repos.NewMark(d), nil, rules(t))
	care := albumCareOf(t, d, lib, nil)
	server := serve(t, d, lib)

	within(t, "picking all", pageBudget, func() {
		postLocation(t, server, "/auswahl", url.Values{"alle": {"dazu"}})
	})
	timed(t, server, "/bibliothek?auswahl=1")
	timed(t, server, "/bibliothek?auswahl=1&nur=1&ansicht=liste")

	// The finds of a search over all of them (L-07).
	words := repos.NewLyrics(d)
	for _, e := range entries {
		if err := words.PutFind(e.Album.Folder, repos.Find{Name: "1.flac", Lyric: model.Lyric{Text: "a"}}); err != nil {
			t.Fatal(err)
		}
	}
	timed(t, server, "/auswahl/liedtexte")

	// The form of all of them, and the preview of a change to all (T-01).
	queue, runs := jobs.New(), jobs.New()
	ctx, stop := context.WithCancel(context.Background())
	var served sync.WaitGroup
	served.Go(func() { queue.Serve(ctx) })
	served.Go(func() { runs.Serve(ctx) })
	t.Cleanup(func() { stop(); served.Wait() })
	lib.UseJobs(queue, func() (int64, error) { return 0, nil })
	care.UseRuns(repos.NewChanges(d), runs)
	until(t, runs.Serving)

	within(t, "the form of all", pageBudget, func() { get(t, server, "/auswahl/tags", "de") })
	within(t, "asking for the preview", pageBudget, func() {
		postLocation(t, server, "/auswahl/tags", url.Values{"a.LABEL": {"New"}, "war.LABEL": {""}})
	})
	until(t, func() bool { return care.Many().Stage == albumcare.StagePlanned })
	if n := care.Many().Total; n != speedAlbums {
		t.Errorf("%d albums in the preview", n)
	}
	timed(t, server, "/durchgang?seite=3")

	// The names of all albums are compared in a job (T-04).
	timed(t, server, "/wartung/schreibweisen")
}

// The forms of the wall go back to the same filters, as the page itself
// addresses them.
func TestPickFormAddress(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "A/B", Year: 1991}}}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	_, body := get(t, server, "/bibliothek?auswahl=1&jahrzehnt=1990", "de")
	actions := regexp.MustCompile(`action="(/auswahl\?[^"]*)"`).FindAllStringSubmatch(body, -1)
	if len(actions) < 2 {
		t.Fatal("no forms:", body)
	}
	for _, action := range actions {
		_, at := postLocation(t, server, html.UnescapeString(action[1]), url.Values{"alle": {"dazu"}})
		if at != "/bibliothek?auswahl=1&jahrzehnt=1990" {
			t.Errorf("%s leads to %s", action[1], at)
		}
	}
}
