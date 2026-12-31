package repos

import (
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// SetAlbums sets the albums and sound of a row that has none, and nothing else;
// it makes no row, and leaves a row that knows its albums or was searched since.
func TestSetAlbums(t *testing.T) {
	d := testkit.Database(t)

	matches := NewMatches(d)
	known := []model.Group{{Name: "Known", Tracks: 1}}
	for _, f := range []model.Found{
		{Folder: "auto/old", Problem: model.FolderProblem{Kind: model.ProblemPreview, Text: "failed"}, Searched: time.Unix(5, 0), Candidates: []model.Candidate{{ReleaseID: "r"}}},
		{Folder: "auto/known", Albums: known},
		{Folder: "auto/since", Searched: time.Unix(9, 0)},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}

	groups := []model.Group{{Name: "A", Tracks: 2}, {Name: "B", Tracks: 1}}
	for _, before := range []model.Found{
		{Folder: "auto/old", Problem: model.FolderProblem{Kind: model.ProblemPreview, Text: "failed"}, Searched: time.Unix(5, 0)},
		{Folder: "auto/known"},
		{Folder: "auto/since", Searched: time.Unix(8, 0)},
		{Folder: "auto/gone"},
	} {
		read := model.Found{Albums: groups, Sound: model.Sound{Tracks: 3}}
		if err := matches.SetAlbums(before, read); err != nil {
			t.Fatal(err)
		}
	}
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	old := all["auto/old"]
	if len(old.Albums) != 2 || old.Sound.Tracks != 3 || old.Problem.String() != "preview: failed" || len(old.Candidates) != 1 || !old.Searched.Equal(time.Unix(5, 0)) {
		t.Errorf("auto/old %+v: want the albums set and the rest kept", old)
	}
	if len(all["auto/known"].Albums) != 1 {
		t.Errorf("auto/known %v: want the albums it knew", all["auto/known"].Albums)
	}
	if since := all["auto/since"]; since.Albums != nil {
		t.Errorf("auto/since %v: searched since, so left as it was", since.Albums)
	}
	if _, ok := all["auto/gone"]; ok {
		t.Error("auto/gone: a row was made")
	}
}

// SetFiles knows a row without files by the field, not by the word: an
// album may be called "Files".
func TestSetFiles(t *testing.T) {
	d := testkit.Database(t)

	matches := NewMatches(d)
	if err := matches.Set(model.Found{Folder: "auto/mix", Albums: []model.Group{{Name: "Files", Tracks: 1}, {Name: "B", Tracks: 1}}}); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"01.flac", "other.flac"} {
		if err := matches.SetFiles("auto/mix", []model.Group{{Name: "Files", Tracks: 1, Files: file}, {Name: "B", Tracks: 1, Files: "02.flac"}}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	if got := all["auto/mix"].Albums[0].Files; got != "01.flac" {
		t.Errorf("files %q, want the first ones", got)
	}
}
