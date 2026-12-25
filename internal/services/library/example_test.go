package library

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/paths"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/settings"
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
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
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

// The example is an album that would move; where none would, one that stays,
// and else one whose new folder is taken, said as such. Never one that says
// otherwise than the trial: %aunique and replacements see all albums, and a
// folder nobody may look into is left alone.
func TestExample(t *testing.T) {
	fog := Example{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", New: "Ann/2001 Fog", File: "A.flac"}
	stays := fog
	stays.New = fog.Folder
	taken := Example{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", New: "Ann", File: "A.flac", Clash: true}
	const titleRules = "rules: [{path: $albumartist/$title}]"
	for name, c := range map[string]struct {
		folders []string
		text    string
		want    Example
	}{
		"moves":   {[]string{"Ann/Fog", "Bo/Sea"}, yearRules, fog},
		"stays":   {[]string{"Ann/Fog", "Bo/Sea"}, sameRules, stays},
		"taken":   {[]string{"Ann/1", "Ann/2001 1"}, yearRules, Example{Folder: "Ann/2001 1", Artist: "Ann", Title: "2001 1", New: "Ann/2001 2001 1", File: "A.flac"}},
		"all":     {[]string{"Ann/Fog", "Ann/Sea", "Bo/Sun", "Bo/Moon"}, titleRules, taken},
		"nothing": {nil, yearRules, Example{}},
	} {
		if got, err := exampleService(t, c.folders...).Example(c.text); err != nil || got != c.want {
			t.Errorf("%s: %+v, want %+v, %v", name, got, c.want, err)
		}
	}
	if _, err := exampleService(t, "Ann/Fog").Example("rules: ["); !errors.Is(err, ErrRules) {
		t.Error("rules that do not work:", err)
	}
}

// %aunique may group by other fields than the title: the example counts all
// albums, as the trial does.
func TestExampleApart(t *testing.T) {
	s := exampleService(t)
	var entries []model.Entry
	for _, title := range []string{"Fog", "Sea"} {
		tags := model.Tags{"ALBUM": {title}, "ALBUMARTIST": {"Ann"}, "TITLE": {"A"}, "DATE": {"2001"}}
		entries = append(entries, model.Entry{Album: model.Album{Folder: "Ann/2001 [" + title + "]", Title: title},
			Tracks: []model.TrackRow{{Name: "1.flac", Track: model.Track{Tags: tags}}}})
	}
	if err := s.albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	got, err := s.Example("rules: [{path: '$albumartist/$year%aunique{albumartist year,album}/$title'}]")
	if err != nil || got.New != got.Folder || got.Folder != "Ann/2001 [Fog]" {
		t.Errorf("%+v, %v", got, err)
	}
}

// A folder nobody may look into takes no example, and one in it is none.
func TestExampleShut(t *testing.T) {
	s := exampleService(t, "Ann/Fog", "Bo/Sea")
	if err := s.albums.SetShut(model.Shut{"Ann/2001 Fog"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Example(yearRules); err != nil || got.Folder != "Bo/Sea" || got.Clash {
		t.Errorf("%+v, %v", got, err)
	}
}

// An album the tried rules move comes before one that is misplaced anyway.
func TestExampleAnew(t *testing.T) {
	s := exampleService(t, "Ann/Fog", "new/Sea")
	moved := "rules: [{when: {albumartist: Ann}, path: '$albumartist/$year $album/$title'}, {path: $albumartist/$album/$title}]"
	if got, err := s.Example(moved); err != nil || got.Folder != "Ann/Fog" {
		t.Errorf("%+v, %v", got, err)
	}
}

// The example is worked out once until something is written; while that
// takes long, the page is not held up.
func TestExampleKept(t *testing.T) {
	s := exampleService(t, "Ann/Fog")
	var beat int64
	s.UseJobs(served(t), func() (int64, error) { return beat, nil })
	first, err := s.Example(yearRules)
	if err != nil || first.New != "Ann/2001 Fog" {
		t.Fatalf("%+v, %v", first, err)
	}

	if err := s.albums.Drop([]string{"Ann/Fog"}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Example(yearRules); err != nil || got != first {
		t.Errorf("not kept: %+v, %v", got, err)
	}
	beat++
	if got, err := s.Example(yearRules); err != nil || got != (Example{}) {
		t.Errorf("not counted anew: %+v, %v", got, err)
	}

	// Work that goes on is not waited for.
	s.shown.last = &exampleJob{text: sameRules, beat: beat, done: make(chan struct{})}
	if _, err := s.Example(sameRules); !errors.Is(err, ErrCounting) {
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
	if got, err := s.Example(yearRules); !errors.Is(err, ErrCounting) {
		t.Fatalf("worked out beside the queue: %+v, %v", got, err)
	}

	serve(t, queue)
	if got, err := s.Example(yearRules); err != nil || got.New != "Ann/2001 Fog" {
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
	if got, err := s.Example(yearRules); err == nil {
		t.Fatalf("no tags, yet %+v", got)
	}
	rename("away", "track_tags")
	if got, err := s.Example(yearRules); err != nil || got.New != "Ann/2001 Fog" {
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
		if _, err := s.Example(yearRules); !errors.Is(err, ErrCounting) {
			t.Fatalf("after %d writes: %v", beat, err)
		}
	}
}
