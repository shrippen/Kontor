package repos_test

import (
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A check that is to be made again stays what it was until it was.
func TestCheckedAgain(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entry := oneTrack()
	if err := albums.Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	row := entry.Tracks[0]
	file := model.AlbumFile{Folder: entry.Album.Folder, File: model.File{Name: row.Name, Size: row.Size, Changed: row.Changed}}
	if err := albums.SetChecked(file, model.Cut); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE checked SET again = 1"); err != nil {
		t.Fatal(err)
	}

	due, err := albums.Unchecked(t.Context())
	damaged, err2 := albums.Damaged()
	if err != nil || err2 != nil || len(due) != 1 || len(damaged["A/One"]) != 1 {
		t.Errorf("due %v, damaged %v, %v %v", due, damaged, err, err2)
	}

	if err := albums.SetChecked(file, model.Holed); err != nil {
		t.Fatal(err)
	}
	if due, err := albums.Unchecked(t.Context()); err != nil || len(due) != 0 {
		t.Errorf("checked anew, still due: %v %v", due, err)
	}
}
