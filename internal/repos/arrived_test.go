package repos_test

import (
	"maps"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// A book came in with its import, or when its m4b was written if a join took
// longer; a move keeps the time. What was put there by hand has none.
func TestArrived(t *testing.T) {
	d := testkit.Database(t)
	day := func(n int) time.Time { return time.Date(2026, 12, n, 12, 0, 0, 0, time.UTC) }
	books, changes := repos.NewBooks(d, "Novels"), repos.NewChanges(d).Of("Novels")
	put := func(folder string, written int, others ...model.BookFile) {
		t.Helper()
		file := model.BookFile{File: model.File{Name: "book.m4b", Changed: day(written)}}
		if err := books.Put(model.BookEntry{Folder: folder, Format: "m4b", Audio: 1, Files: append(others, file)}); err != nil {
			t.Fatal(err)
		}
	}
	log := func(on *repos.Changes, kind model.ChangeKind, state model.ChangeState, folder, from string, at int) {
		t.Helper()
		if _, err := on.Add(model.Change{Kind: kind, Origin: model.OriginOwner, State: state, Title: folder, Folder: folder, Replaces: from, Created: day(at)}); err != nil {
			t.Fatal(err)
		}
	}

	put("Ann/Fog", 1, model.BookFile{File: model.File{Name: "cover.jpg", Changed: day(20)}})
	log(changes, model.ChangeImport, model.StateApplied, "Ann/Fog", "", 2)
	put("Ann/Sea", 9)
	log(changes, model.ChangeImport, model.StateApplied, "Ann/Sea", "", 2)
	put("Bo/Tide", 3)
	log(changes, model.ChangeImport, model.StateApplied, "Old/Tide", "", 4)
	log(changes, model.ChangeMove, model.StateApplied, "Bo/Tide", "Old/Tide", 6)

	put("Bo/Hand", 5)
	log(changes, model.ChangeMove, model.StateApplied, "Bo/Hand", "Old/Hand", 6)
	put("Cy/Back", 5)
	log(changes, model.ChangeImport, model.StateUndone, "Cy/Back", "", 6)
	put("Cy/Plays", 5)
	log(changes.Of("Plays"), model.ChangeImport, model.StateApplied, "Cy/Plays", "", 6)

	got, err := books.Arrived()
	want := map[string]time.Time{"Ann/Fog": day(2), "Ann/Sea": day(9), "Bo/Tide": day(4)}
	if err != nil || !maps.EqualFunc(got, want, time.Time.Equal) {
		t.Errorf("%v, %v; want %v", got, err, want)
	}
}
