package inbox

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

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
