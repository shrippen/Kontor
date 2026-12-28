package library

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// exampleService knows the albums in these folders ("Artist/Album"), all of
// 2001, under the rule $albumartist/$album.
func exampleService(t *testing.T, folders ...string) *Service {
	t.Helper()
	s, _ := exampleIn(t, folders...)
	return s
}

// exampleIn is exampleService with its database.
func exampleIn(t *testing.T, folders ...string) (*Service, *sql.DB) {
	t.Helper()
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	for _, folder := range folders {
		artist, title := filepath.Split(folder)
		artist = filepath.Clean(artist)
		tags := model.Tags{"ALBUM": {title}, "ALBUMARTIST": {artist}, "TITLE": {"A"}, "DATE": {"2001"}}
		entry := model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: title},
			Tracks: []model.TrackRow{{Name: "0.flac", Track: model.Track{Problem: "broken"}}, {Name: "1.flac", Track: model.Track{Tags: tags}}}}
		if err := albums.Put([]model.Entry{entry}); err != nil {
			t.Fatal(err)
		}
	}
	rules, err := paths.New(settings.Paths{Rules: []settings.PathRule{{Path: "$albumartist/$album/$title"}}})
	if err != nil {
		t.Fatal(err)
	}
	return New(albums, repos.NewMark(d), nil, rules), d
}

const (
	sameRules = "rules: [{path: $albumartist/$album/$title}]"
	yearRules = "rules: [{path: '$albumartist/$year $album/$title'}]"
)

// ofKind is the example of one kind that the rules in text show.
func ofKind(t *testing.T, s *Service, text string, kind model.ExampleKind) Example {
	t.Helper()
	shown, err := s.Shown(text)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(shown.Examples, func(e Example) bool { return e.Kind == kind })
	if i < 0 {
		t.Fatalf("no example of %s: %+v", kind, shown)
	}
	return shown.Examples[i]
}

// put takes albums in: folder → tags of their only track.
func put(t *testing.T, s *Service, albums map[string]model.Tags) {
	t.Helper()
	var entries []model.Entry
	for folder, tags := range albums {
		entries = append(entries, model.Entry{Album: model.Album{Folder: folder, Title: tags[model.TagAlbum][0]},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: tags}}}})
	}
	if err := s.albums.Put(entries); err != nil {
		t.Fatal(err)
	}
}

// An example is the album of its kind taken in last, said to be taken where
// its new folder is; a kind without an album gets an invented one. Each tells
// the rule that placed it.
func TestExample(t *testing.T) {
	s := exampleService(t, "Ann/Fog", "Bo/Sea")
	if err := s.albums.Note([]model.Note{{Folder: "Bo/Sea", Added: time.Unix(5, 0)}}); err != nil {
		t.Fatal(err)
	}
	const rules = "rules: [{when: {comp: '1'}, path: Sampler/$album/$title}, {path: '$albumartist/$year $album/$title'}]"
	want := Example{Kind: model.ExampleAlbum, Folder: "Bo/Sea", Artist: "Bo", Title: "Sea", New: "Bo/2001 Sea", File: "A.flac", Rule: 2}
	if got := ofKind(t, s, rules, model.ExampleAlbum); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	want = Example{Kind: model.ExampleSampler, Artist: "Various Artists", Title: "Küstenfunk", New: "Sampler/Küstenfunk", File: "Ebbe.flac", Rule: 1, When: "comp: 1"}
	if got := ofKind(t, s, rules, model.ExampleSampler); got != want {
		t.Errorf("%+v, want %+v", got, want)
	}

	if got := ofKind(t, s, "rules: [{path: $albumartist/$title}]", model.ExampleAlbum); got.Clash {
		t.Errorf("free, yet taken: %+v", got)
	}
	if got := ofKind(t, exampleService(t, "Ann/Fog", "Ann/Sea"), "rules: [{path: $albumartist/$title}]", model.ExampleAlbum); !got.Clash || got.New != "Ann" {
		t.Errorf("not said to be taken: %+v", got)
	}
	if _, err := s.Shown("rules: ["); !errors.Is(err, ErrRules) {
		t.Error("rules that do not work:", err)
	}
}

// A rule that places nothing is told: for certain behind one with the same
// condition, else as a count of the albums.
func TestIdleRules(t *testing.T) {
	const rules = "rules: [{when: {comp: '1'}, path: a/$title}, {when: {comp: '1'}, path: b/$title}, {path: $albumartist/$title}]"
	shown, err := exampleService(t, "Ann/Fog").Shown(rules)
	want := []Idle{{Rule: 1, When: "comp: 1"}, {Rule: 2, When: "comp: 1", By: 1}}
	if err != nil || shown.Counted != 1 || !slices.Equal(shown.Idle, want) {
		t.Errorf("%+v, %v", shown, err)
	}

	shown, err = exampleService(t).Shown(rules) // nothing to count
	if err != nil || !slices.Equal(shown.Idle, want[1:]) {
		t.Errorf("%+v, %v", shown, err)
	}
}

// %aunique may group by other fields than the title: the example counts all
// albums, as the trial does.
func TestExampleApart(t *testing.T) {
	s := exampleService(t)
	albums := map[string]model.Tags{}
	for _, title := range []string{"Fog", "Sea"} {
		albums["Ann/2001 ["+title+"]"] = model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}, "DATE": {"2001"}}
	}
	put(t, s, albums)
	got := ofKind(t, s, "rules: [{path: '$albumartist/$year%aunique{albumartist year,album}/$title'}]", model.ExampleAlbum)
	if got.New != got.Folder || got.Folder != "Ann/2001 [Fog]" {
		t.Errorf("%+v", got)
	}
}

// A folder nobody may look into takes no album, and one in it is no example.
func TestExampleShut(t *testing.T) {
	s := exampleService(t, "Ann/Fog", "Bo/Sea")
	if err := s.albums.SetShut(model.Shut{"Ann/2001 Fog"}); err != nil {
		t.Fatal(err)
	}
	if got := ofKind(t, s, yearRules, model.ExampleAlbum); got.Folder != "Ann/Fog" || !got.Clash {
		t.Errorf("not said to be taken: %+v", got)
	}
	if err := s.albums.SetShut(model.Shut{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	if got := ofKind(t, s, yearRules, model.ExampleAlbum); got.Folder != "Bo/Sea" || got.Clash {
		t.Errorf("%+v", got)
	}
}

// The examples are worked out once until something is written; while that
// takes long, the page is not held up.
func TestExampleKept(t *testing.T) {
	s := exampleService(t, "Ann/Fog")
	var beat int64
	s.UseJobs(served(t), func() (int64, error) { return beat, nil })
	first := ofKind(t, s, yearRules, model.ExampleAlbum)
	if first.New != "Ann/2001 Fog" {
		t.Fatalf("%+v", first)
	}

	// Saving rules writes to kontor.yaml, not to the database.
	if got := ofKind(t, s, sameRules, model.ExampleAlbum); got.New == first.New {
		t.Errorf("shows the example of other rules: %+v", got)
	}
	ofKind(t, s, yearRules, model.ExampleAlbum)

	if err := s.albums.Drop([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	if got := ofKind(t, s, yearRules, model.ExampleAlbum); got != first {
		t.Errorf("not kept: %+v", got)
	}
	beat++
	if got := ofKind(t, s, yearRules, model.ExampleAlbum); got.Folder != "" {
		t.Errorf("not counted anew: %+v", got)
	}

	// Work that goes on is not waited for.
	s.shown.examples.last = &onceJob[Shown]{ask: sameRules, beat: beat, done: make(chan struct{})}
	if _, err := s.Shown(sameRules); !errors.Is(err, ErrCounting) {
		t.Error("the page waits:", err)
	}
}

// served is a queue that runs its jobs until the test is over.
func served(t *testing.T) *jobs.Queue {
	t.Helper()
	queue := jobs.New()
	serve(t, queue)
	return queue
}

func serve(t *testing.T, queue *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		queue.Serve(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}

// Only jobs work in the background: without them serving, no example comes.
func TestExampleByJobs(t *testing.T) {
	s := exampleService(t, "Ann/Fog")
	queue := jobs.New()
	s.UseJobs(queue, func() (int64, error) { return 0, nil })
	if got, err := s.Shown(yearRules); !errors.Is(err, ErrCounting) {
		t.Fatalf("worked out beside the queue: %+v, %v", got, err)
	}

	serve(t, queue)
	if got, err := s.Shown(yearRules); err != nil || got.Examples[0].New != "Ann/2001 Fog" {
		t.Errorf("%+v, %v", got, err)
	}
}

// Work that failed is tried again, with nothing written meanwhile.
func TestExampleRetried(t *testing.T) {
	s, d := exampleIn(t, "Ann/Fog")
	s.UseJobs(served(t), func() (int64, error) { return 0, nil })
	rename := func(from, to string) {
		t.Helper()
		if _, err := d.Exec("ALTER TABLE " + from + " RENAME TO " + to); err != nil {
			t.Fatal(err)
		}
	}

	rename("track_tags", "away")
	if got, err := s.Shown(yearRules); err == nil {
		t.Fatalf("no tags, yet %+v", got)
	}
	rename("away", "track_tags")
	if got, err := s.Shown(yearRules); err != nil || got.Examples[0].New != "Ann/2001 Fog" {
		t.Errorf("not tried again: %+v, %v", got, err)
	}
}

// Work that waits for rules or a library that changed since is dropped: a
// queue that stands still does not run full.
func TestExampleDropped(t *testing.T) {
	s := exampleService(t, "Ann/Fog")
	var beat int64
	s.UseJobs(jobs.New(), func() (int64, error) { return beat, nil })
	for range jobs.Limit + 2 {
		beat++
		if _, err := s.Shown(yearRules); !errors.Is(err, ErrCounting) {
			t.Fatalf("after %d writes: %v", beat, err)
		}
	}
}
