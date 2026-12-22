package inbox

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

const (
	linkedRelease = "11111111-2222-3333-4444-555555555555"
	fogPage       = "https://ann.bandcamp.com/album/fog"
)

// newSource is a service with a folder without names, whose page
// MusicBrainz links to a release.
func newSource(t *testing.T) *waitWorld {
	w := newWait(t, "bootleg/Live")
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "prepare/Fog/01.flac"), model.Tags{"TITLE": {"One"}})
	w.answers = map[string]string{
		"/url": `{"urls":[{"relations":[{"release":{"id":"` + linkedRelease + `","title":"Fog","date":"2001"}}]}]}`,
		"/release/" + linkedRelease: `{"id":"` + linkedRelease + `","title":"Fog","date":"2001","artist-credit":[{"name":"Ann","artist":{"id":"a","name":"Ann"}}],
			"media":[{"position":1,"track-count":1,"tracks":[{"id":"t","position":1,"number":"1","title":"One","recording":{"id":"r","title":"One"},"artist-credit":[{"name":"Ann","artist":{"id":"a","name":"Ann"}}]}]}]}`,
	}
	w.pass(t, time.Now().Add(time.Minute))
	served(t, w.Service)
	return w
}

// The page an album comes from finds its release, also without names in
// the tags (W-02).
func TestSource(t *testing.T) {
	w := newSource(t)
	if row := w.row(t, "prepare/Fog"); row.Problem == "" || w.searches != 0 {
		t.Fatalf("before: %+v, %d searches", row, w.searches)
	}
	if err := w.SetSource("prepare/Fog", " "+fogPage+" "); err != nil {
		t.Fatal(err)
	}
	if !w.queue.Busy(askSearch, "prepare/Fog") {
		t.Error("no search is queued")
	}
	if err := w.takeAsked(context.Background(), ask{kind: askSearch, folder: "prepare/Fog"}); err != nil {
		t.Fatal(err)
	}
	row := w.row(t, "prepare/Fog")
	if row.Problem != "" || len(row.Candidates) != 1 {
		t.Fatalf("after: %+v", row)
	}
	if c := row.Candidates[0]; c.ReleaseID != linkedRelease || c.Artist != "Ann" || c.Tracks != 1 || c.Year != 2001 || c.Match == 0 {
		t.Errorf("candidate %+v", c)
	}
}

// The page stays with an album in another lane, until it is forgotten; one
// in bootleg has none.
func TestSourceStays(t *testing.T) {
	w := newSource(t)
	if err := w.SetSource("prepare/Fog", fogPage); err != nil {
		t.Fatal(err)
	}
	row := w.row(t, "prepare/Fog")
	row.Folder = "preview/Fog"
	if err := w.matches.Set(row); err != nil {
		t.Fatal(err)
	}
	results, err := w.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		want := Come{URL: fogPage, Host: "ann.bandcamp.com"}
		if r.Bootleg {
			want = Come{}
		}
		if r.Source != want {
			t.Errorf("%s: source %+v, want %+v", r.Folder, r.Source, want)
		}
	}

	if err := w.SetSource("prepare/Fog", ""); err != nil {
		t.Fatal(err)
	}
	if sources, err := w.matches.Sources(); err != nil || len(sources) != 0 {
		t.Errorf("not forgotten: %v %v", sources, err)
	}
}

func TestSourceRefuses(t *testing.T) {
	w := newSource(t)
	for address, folder := range map[string]string{"bandcamp": "prepare/Fog", "javascript:alert(1)": "prepare/Fog", "file:///etc/x": "prepare/Fog", "https://": "prepare/Fog", "https://me:secret@shop.example/1": "prepare/Fog"} {
		if err := w.SetSource(folder, address); !errors.Is(err, ErrSource) {
			t.Errorf("%s: %v", address, err)
		}
	}
	if err := w.SetSource("bootleg/Live", fogPage); !errors.Is(err, ErrNoRelease) {
		t.Errorf("bootleg: %v", err)
	}
	if err := w.SetSource("prepare/None", fogPage); !errors.Is(err, ErrNoFolder) {
		t.Errorf("unknown folder: %v", err)
	}
	if sources, err := w.matches.Sources(); err != nil || len(sources) != 0 {
		t.Errorf("stored: %v %v", sources, err)
	}
}

// A release the names find too is offered once, with what the search tells.
func TestSourceTwin(t *testing.T) {
	w := newWait(t, "prepare/Fog")
	w.answers = map[string]string{
		"/url":     `{"urls":[{"relations":[{"release":{"id":"` + linkedRelease + `","title":"Fog"}},{"release":{"id":"other","title":"Fog"}}]}]}`,
		"/release": `{"releases":[{"id":"` + linkedRelease + `","title":"Fog","track-count":7}]}`,
	}
	if err := w.matches.SetSource("Fog", fogPage); err != nil {
		t.Fatal(err)
	}
	got, err := w.candidates(context.Background(), "prepare/Fog", model.Query{Artist: "Ann", Album: "Fog"}, askAnew)
	if err != nil || len(got) != 2 || got[0].Tracks != 7 || got[1].ReleaseID != "other" {
		t.Errorf("%+v %v", got, err)
	}
}
