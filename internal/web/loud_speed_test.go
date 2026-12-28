package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// loudless is a catalogue of full size without loudness values.
func loudless(t *testing.T, albums *repos.Albums) {
	t.Helper()
	entries := make([]model.Entry, speedAlbums)
	for i := range entries {
		entries[i] = model.Entry{Album: model.Album{Folder: fmt.Sprintf("Ann %d/Fog", i), Artist: "Ann", Title: "Fog", Tracks: 18}, Loudless: true}
		for n := range 18 {
			entries[i].Tracks = append(entries[i].Tracks, model.TrackRow{Name: fmt.Sprintf("%02d.flac", n), Title: "Harbour", Track: model.Track{Tags: model.Tags{}}})
		}
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
}

// "Compute for all" answers within the budget at full size: the files are read
// in the run, and the page lists the albums in pages (A-05).
func TestSpeedLoudness(t *testing.T) {
	skipRaced(t)

	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	loudless(t, albums)
	folders := testkit.Folders(t)
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	care := albumCareOf(t, d, lib, folders)
	care.UseMeter(even{}, -18, plan.TagRules{}, jobs.New()) // never served: the albums wait
	server, in := serveInbox(t, d, lib, folders, nil)

	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	go queues[in].Serve(ctx)
	for !queues[in].Serving() {
		time.Sleep(time.Millisecond)
	}

	within(t, "POST alle", pageBudget, func() {
		// Each try asks anew, not while the one before waits.
		post(t, server, "/wartung/lautheit/anhalten", nil, "same-origin")
		if code := post(t, server, "/wartung/lautheit", url.Values{"alle": {"1"}}, "same-origin"); code != http.StatusSeeOther {
			t.Error(code)
		}
	})
	timed(t, server, "/wartung/lautheit")
	timed(t, server, "/wartung/lautheit?ab=6950")
	_, body := get(t, server, "/wartung/lautheit", "de")
	if rows := strings.Count(body, `data-card="title"`); rows != 50 {
		t.Errorf("rows: %d", rows)
	}
}
