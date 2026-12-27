package library_test

import (
	"maps"
	"slices"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// The genre rules in use go over the library as one run: only albums that
// change, none with a protected genre, all taken back together.
func TestGenresRun(t *testing.T) {
	w := &trip{world: editable(t)}
	w.library.UseRuns(repos.NewChanges(w.db), served(t))
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "GENRE": {"pop-rock", "Rock", "live"}})
	w.audio(t, "Bo/Sun/1.flac", model.Tags{"ALBUM": {"Sun"}, "ALBUMARTIST": {"Bo"}, "GENRE": {"Jazz"}})
	w.audio(t, "Cy/Ice/1.flac", model.Tags{"ALBUM": {"Ice"}, "ALBUMARTIST": {"Cy"}, "GENRE": {"live"}})
	w.audio(t, "Di/Own/1.flac", model.Tags{"ALBUM": {"Own"}, "ALBUMARTIST": {"Di"}, "GENRE": {"Pop Rock"}})
	w.scan(t, library.Result{Albums: 4, Read: 4})
	if err := repos.NewAlbums(w.db).Keep("Di/Own", "GENRES"); err != nil {
		t.Fatal(err)
	}
	w.library.UseTags(settings.Tags{Keep: []string{"GENRE"}, Genres: settings.Genres{
		Map:  map[string]settings.GenreList{"Pop Rock": {"Rock"}},
		Drop: []string{"live"},
	}})
	before := testkit.Tree(t, w.folders[model.RootLibrary])

	if err := w.library.AskGenres(); err != nil {
		t.Fatal(err)
	}
	preview := w.stage(t, library.StagePlanned)
	var folders []string
	for _, one := range preview.Albums {
		folders = append(folders, one.Folder)
	}
	if !slices.Equal(folders, []string{"Ann/Fog", "Cy/Ice"}) || preview.Changed != 2 || preview.Unchanged != 0 {
		t.Fatalf("preview %q, %d changed, %d not", folders, preview.Changed, preview.Unchanged)
	}

	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, library.StageDone)
	if done.Done != 2 || len(done.Skipped) != 0 {
		t.Fatalf("done %d, skipped %v", done.Done, done.Skipped)
	}
	for folder, want := range map[string][]string{"Ann/Fog": {"Rock"}, "Cy/Ice": nil, "Di/Own": {"Pop Rock"}} {
		entry, err := repos.NewAlbums(w.db).Entry(folder)
		if err != nil {
			t.Fatal(err)
		}
		if got := entry.Tracks[0].Tags["GENRE"]; !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", folder, got, want)
		}
	}

	if err := w.library.AskBack(done.Run); err != nil {
		t.Fatal(err)
	}
	w.stage(t, library.StageDone)
	if !maps.Equal(before, testkit.Tree(t, w.folders[model.RootLibrary])) {
		t.Error("taking the run back leaves another tree")
	}
}

// The comparison with MusicBrainz does not offer what the genre rules merge or
// leave out, nor to clear the genre.
func TestCompareGenreRules(t *testing.T) {
	for _, genre := range []string{"pop rock", "live"} {
		release := fogEntry()
		for _, track := range release.Tracks {
			track.Tags["GENRE"] = []string{genre}
		}
		w, _ := comparing(t, release, settings.Tags{Genres: settings.Genres{
			Map: map[string]settings.GenreList{"Pop Rock": {"Pop"}}, Drop: []string{"live"},
		}})
		for _, field := range w.compared(t, fogID).Fields {
			if field.Tag == model.TagGenre && field.Differ {
				t.Errorf("%s: offered %+v", genre, field)
			}
		}
	}
}

// A protection set after the preview holds in the run.
func TestGenresKeptLater(t *testing.T) {
	w := &trip{world: editable(t)}
	w.library.UseRuns(repos.NewChanges(w.db), served(t))
	w.audio(t, "Ann/Fog/1.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "GENRE": {"live"}})
	w.audio(t, "Cy/Ice/1.flac", model.Tags{"ALBUM": {"Ice"}, "ALBUMARTIST": {"Cy"}, "GENRE": {"live"}})
	w.scan(t, library.Result{Albums: 2, Read: 2})
	w.library.UseTags(settings.Tags{Genres: settings.Genres{Drop: []string{"live"}}})
	before := testkit.Tree(t, w.folders[model.RootLibrary])[w.path("Ann/Fog/1.flac")]

	if err := w.library.AskGenres(); err != nil {
		t.Fatal(err)
	}
	preview := w.stage(t, library.StagePlanned)
	if err := repos.NewAlbums(w.db).Keep("Ann/Fog", "GENRE"); err != nil {
		t.Fatal(err)
	}
	if err := w.library.AskRun(preview.ID); err != nil {
		t.Fatal(err)
	}
	done := w.stage(t, library.StageDone)

	if done.Done != 1 || len(done.Skipped) != 1 || done.Skipped[0].Folder != "Ann/Fog" || done.Skipped[0].Why != "protected" {
		t.Errorf("run: %d done, skipped %+v", done.Done, done.Skipped)
	}
	if testkit.Tree(t, w.folders[model.RootLibrary])[w.path("Ann/Fog/1.flac")] != before {
		t.Error("the protected genre was written")
	}
}
