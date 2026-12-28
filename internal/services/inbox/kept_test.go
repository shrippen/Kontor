package inbox

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// What the owner protected on an album (T-03) stays when another copy takes
// its place: MusicBrainz' title is not written, its album name is.
func TestReplaceKeepsProtected(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	const old = "Ann/Old Fog"
	tags := model.Tags{"ALBUM": {"My Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Mine"},
		"TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {foggy}}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], old, "01.flac"), tags)
	albums := repos.NewAlbums(w.db)
	must(t, albums.Put([]model.Entry{{Album: model.Album{Folder: old, Artist: "Ann", Title: "My Fog", ReleaseID: foggy},
		Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: tags}}}}}))
	must(t, albums.Keep(old, "TITLE"))

	preview, err := w.PreviewReplace(context.Background(), "auto/Fog", foggy)
	must(t, err)
	var titles, names []string
	for _, step := range preview.Change.Steps {
		titles, names = append(titles, step.After["TITLE"]...), append(names, step.After["ALBUM"]...)
	}
	if !slices.Contains(titles, "Mine") || slices.Contains(titles, "One") || slices.Contains(names, "My Fog") {
		t.Errorf("titles %q, albums %q", titles, names)
	}
	// The report tells the protected field as the owner's (#291).
	reports(t, w, preview.Change.ID, model.SrcOwner, "TITLE")
}

// A replacement shown before the field was protected is not written either
// (T-03).
func TestReplaceKeptSince(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	const old = "Ann/Old Fog"
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"Mine"},
		"TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {foggy}}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], old, "01.flac"), tags)
	albums := repos.NewAlbums(w.db)
	must(t, albums.Put([]model.Entry{{Album: model.Album{Folder: old, Artist: "Ann", Title: "Fog", ReleaseID: foggy},
		Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: tags}}}}}))

	preview, err := w.PreviewReplace(context.Background(), "auto/Fog", foggy)
	must(t, err)
	must(t, albums.Keep(old, "TITLE"))

	if err := w.changes.Apply(preview.Change.ID); err == nil {
		t.Error("an old replacement wrote over a protected field")
	}
}

// A protected name goes to the file with the list it came with: where
// MusicBrainz names it too, its list replaces that of another artist (T-03).
func TestReplaceKeptNames(t *testing.T) {
	w := fogWorld(t, "auto/Fog", true)
	const old = "Ann/Old Fog"
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "ARTIST": {"Ann"}, "TITLE": {"One"},
		"TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {foggy}}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], old, "01.flac"), tags)
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "auto/Fog", "01.flac"), model.Tags{"ALBUM": {"Fog"},
		"ARTIST": {"Joe"}, "ARTISTS": {"Joe"}, "ALBUMARTIST": {"Joe"}, "ALBUMARTISTS": {"Joe"},
		"TITLE": {"One"}, "TRACKNUMBER": {"1"}})
	albums := repos.NewAlbums(w.db)
	must(t, albums.Put([]model.Entry{{Album: model.Album{Folder: old, Artist: "Ann", Title: "Fog", ReleaseID: foggy},
		Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: tags}}}}}))
	must(t, albums.Keep(old, "ARTIST"))
	must(t, albums.Keep(old, "ALBUMARTIST"))

	preview, err := w.PreviewReplace(context.Background(), "auto/Fog", foggy)
	must(t, err)
	must(t, w.changes.Apply(preview.Change.ID))

	namedInFile(t, w, preview.Change, "Ann")
	if id, err := repos.NewChanges(w.db).ImportOf(preview.Change.Folder); err != nil || id != preview.Change.ID {
		t.Errorf("import of the replacement: %d %v", id, err)
	}
}

// Completing an album whose names are protected: the track gets the album's
// name in the list too, not the one MusicBrainz credits (T-03).
func TestJoinKeptNames(t *testing.T) {
	const old, credit = "久石譲/Fog", "Joe Hisaishi"
	byJoe := `"artist-credit":[{"name":"` + credit + `","artist":{"id":"a","name":"久石譲"}}]`
	track := func(n, title string) string {
		return strings.ReplaceAll(disc(n, title), byAnn, byJoe)
	}
	w := fogWorld(t, "auto/Fog", true)
	// The release has a second disc, which the album lacks.
	w.answers["/release/"+foggy] = `{"id":"` + foggy + `","title":"Fog","date":"2002",` + byJoe +
		`,"media":[` + track("1", "One") + `,` + track("2", "Two") + `]}`
	tags := model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"久石譲"}, "ARTIST": {"久石譲"}, "TITLE": {"One"},
		"DISCNUMBER": {"1"}, "TRACKNUMBER": {"1"}, "MUSICBRAINZ_ALBUMID": {foggy}}
	testkit.Audio(t, filepath.Join(w.folders[model.RootLibrary], old, "01.flac"), tags)
	testkit.Audio(t, filepath.Join(w.folders[model.RootInbox], "auto/Fog", "01.flac"), model.Tags{"ALBUM": {"Fog"},
		"ARTIST": {credit}, "ARTISTS": {credit}, "ALBUMARTIST": {credit}, "ALBUMARTISTS": {credit},
		"TITLE": {"Two"}, "DISCNUMBER": {"2"}, "TRACKNUMBER": {"1"}})
	albums := repos.NewAlbums(w.db)
	must(t, albums.Put([]model.Entry{{Album: model.Album{Folder: old, Artist: "久石譲", Title: "Fog", ReleaseID: foggy},
		Tracks: []model.TrackRow{{Name: "01.flac", Track: model.Track{Tags: tags}}}}}))
	must(t, albums.Keep(old, "ARTIST"))
	must(t, albums.Keep(old, "ALBUMARTIST"))

	preview, err := w.PreviewJoin(context.Background(), "auto/Fog", foggy)
	must(t, err)
	must(t, w.changes.Apply(preview.Change.ID))
	namedInFile(t, w, preview.Change, "久石譲")
	// The report of a completion is of the added track, and found by the album (#291).
	reports(t, w, preview.Change.ID, model.SrcOwner, "ARTIST")
	if id, err := repos.NewChanges(w.db).ImportOf(old); err != nil || id != preview.Change.ID {
		t.Errorf("import of the album: %d %v", id, err)
	}
}

// reports wants the stored report of a change, picked by the owner, with this
// one source for a field.
func reports(t *testing.T, w *waitWorld, id int64, from model.FieldSource, field string) {
	t.Helper()
	report, err := repos.NewChanges(w.db).Report(id)
	must(t, err)
	if report == nil || report.Why != model.ChoicePicked && report.Why != model.ChoiceEntered || report.Chosen == nil || report.Chosen.ID != foggy {
		t.Fatalf("report %+v", report)
	}
	at := slices.IndexFunc(report.Fields, func(f model.FieldOrigin) bool { return f.Name == field })
	if at < 0 || len(report.Fields[at].From) != 1 || report.Fields[at].From[0].Source != from {
		t.Errorf("%s: %+v", field, report.Fields)
	}
}

// namedInFile reads the one file c put into the library: each of its artist
// fields says name.
func namedInFile(t *testing.T, w *waitWorld, c model.Change, name string) {
	t.Helper()
	var file string
	for _, step := range c.Steps {
		if step.To.Root == model.RootLibrary && filepath.Ext(step.To.Rel) == ".flac" {
			file = filepath.Join(w.folders[model.RootLibrary], step.To.Rel)
		}
	}
	got, err := scan.Tags(file)
	must(t, err)
	for _, field := range []string{"ARTIST", "ARTISTS", "ALBUMARTIST", "ALBUMARTISTS"} {
		if !slices.Equal(got[field], []string{name}) {
			t.Errorf("%s: %q", field, got[field])
		}
	}
}
