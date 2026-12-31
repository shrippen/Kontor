package repos_test

import (
	"context"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The checks of the night ask at the same moment which files they have to do. That
// takes seconds in a large library, so none may need the lock another writer holds.
func TestUndoneNeedsNoLock(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{oneTrack()}); err != nil {
		t.Fatal(err)
	}

	writer, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback()

	for name, ask := range undone(t.Context(), albums) {
		if n, err := ask(); err != nil || n != 1 {
			t.Errorf("%s while another writes: %d, %v; want 1", name, n, err)
		}
	}
}

// What was found of a file that is gone is forgotten.
func TestUndoneForgets(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	gone := model.AlbumFile{Folder: "A/One", File: model.File{Name: "01.flac", Size: 7, Changed: time.Unix(5, 0)}}
	for _, err := range []error{
		albums.SetCutoff(gone, model.Cutoff{Hz: 16000}),
		albums.SetChecked(gone, ""),
		albums.SetPrint(gone, time.Minute, []uint32{1}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	other := model.SoundRecording{Title: "Fog"}
	if err := albums.SetHeard(gone, other, "", time.Unix(9, 0)); err != nil {
		t.Fatal(err)
	}

	for name, ask := range undone(t.Context(), albums) {
		if _, err := ask(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, table := range []string{"cutoffs", "checked", "prints", "heard"} {
		var n int
		if err := d.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s keeps %d of files that are gone, %v", table, n, err)
		}
	}
}

// A file that is back before its row is deleted keeps it.
func TestUndoneKeepsBack(t *testing.T) {
	d := testkit.Database(t)
	entry := oneTrack()
	file := model.AlbumFile{Folder: entry.Album.Folder, File: model.File{Name: "01.flac", Size: 7, Changed: time.Unix(5, 0)}}
	if err := repos.NewAlbums(d).SetChecked(file, ""); err != nil {
		t.Fatal(err)
	}

	between := testkit.Between(t, d, "SELECT folder, name FROM checked", func() {
		if err := repos.NewAlbums(d).Put([]model.Entry{entry}); err != nil {
			t.Error(err)
		}
	})
	if files, err := repos.NewAlbums(between).Unchecked(t.Context()); err != nil || len(files) != 0 {
		t.Errorf("%v %v, want none: it was checked", files, err)
	}
}

// oneTrack is an album with one file.
func oneTrack() model.Entry {
	return model.Entry{Album: model.Album{Folder: "A/One"}, Tracks: []model.TrackRow{
		{Name: "01.flac", Track: model.Track{Size: 7, Changed: time.Unix(5, 0)}},
	}}
}

// undone is what each check has to do, as a number of files or albums.
func undone(ctx context.Context, albums *repos.Albums) map[string]func() (int, error) {
	return map[string]func() (int, error){
		"Uncut":     func() (int, error) { files, err := albums.Uncut(ctx); return len(files), err },
		"Unchecked": func() (int, error) { files, err := albums.Unchecked(ctx); return len(files), err },
		"Unprinted": func() (int, error) { files, err := albums.Unprinted(ctx); return len(files), err },
		"DueSound":  func() (int, error) { found, err := albums.DueSound(ctx, repos.Due{}, 10); return len(found), err },
	}
}
