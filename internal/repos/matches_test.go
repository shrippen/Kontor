package repos

import (
	"path/filepath"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// SetAlbums sets the albums of a row that has none, and nothing else; it
// makes no row, and leaves the albums of a row that knows them.
func TestSetAlbums(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	matches := NewMatches(d)
	known := []model.Group{{Name: "Known", Tracks: 1}}
	for _, f := range []model.Found{
		{Folder: "auto/old", Problem: "preview: failed", Searched: time.Unix(5, 0), Candidates: []model.Candidate{{ReleaseID: "r"}}},
		{Folder: "auto/known", Albums: known},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}

	groups := []model.Group{{Name: "A", Tracks: 2}, {Name: "B", Tracks: 1}}
	for _, folder := range []string{"auto/old", "auto/known", "auto/gone"} {
		if err := matches.SetAlbums(folder, groups); err != nil {
			t.Fatal(err)
		}
	}
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	old := all["auto/old"]
	if len(old.Albums) != 2 || old.Problem != "preview: failed" || len(old.Candidates) != 1 || !old.Searched.Equal(time.Unix(5, 0)) {
		t.Errorf("auto/old %+v: want the albums set and the rest kept", old)
	}
	if len(all["auto/known"].Albums) != 1 {
		t.Errorf("auto/known %v: want the albums it knew", all["auto/known"].Albums)
	}
	if _, ok := all["auto/gone"]; ok {
		t.Error("auto/gone: a row was made")
	}
}
