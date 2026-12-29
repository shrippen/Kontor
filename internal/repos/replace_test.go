package repos

import (
	"database/sql"
	"maps"
	"testing"

	"kontor/internal/model"
	"kontor/internal/testkit"
)

// failOn makes the database refuse an event, e.g. "INSERT ON plain", for the
// row of the folder "bad".
func failOn(t *testing.T, d *sql.DB, event, row string) {
	t.Helper()
	trigger := "CREATE TRIGGER fail BEFORE " + event + " WHEN " + row + ".folder = 'bad' BEGIN SELECT RAISE(ABORT, 'refused'); END"
	if _, err := d.Exec(trigger); err != nil {
		t.Fatal(err)
	}
}

// replaces checks that set puts its entries in place of the old ones, and
// leaves the old ones when one of the new cannot be stored.
func replaces[V comparable](t *testing.T, d *sql.DB, table string, set func(map[string]V) error, get func() (map[string]V, error), first, second V) {
	t.Helper()
	check := func(want map[string]V) {
		t.Helper()
		got, err := get()
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", table, got, want)
		}
	}

	for _, entries := range []map[string]V{
		{"a": first, "b": first},
		{"b": second, "c": second},
		{},
		{"a": first},
	} {
		if err := set(entries); err != nil {
			t.Fatal(err)
		}
		check(entries)
	}

	// Several, so that some are stored before the refused one.
	failOn(t, d, "INSERT ON "+table, "NEW")
	if err := set(map[string]V{"b": second, "c": second, "bad": second}); err == nil {
		t.Errorf("%s: no error", table)
	}
	check(map[string]V{"a": first})
}

func TestSetLeftovers(t *testing.T) {
	d := testkit.Database(t)
	albums := NewAlbums(d)
	replaces(t, d, "leftovers", albums.SetLeftovers, albums.Leftovers, 1, 2)
}

func TestSetStrays(t *testing.T) {
	d := testkit.Database(t)
	albums := NewAlbums(d)
	replaces(t, d, "strays", albums.SetStrays, albums.Strays,
		model.Stray{Album: "x", Lyrics: 3, Taken: 1}, model.Stray{Album: "y", Lyrics: 5, Taken: 2})
}

func TestSetPlains(t *testing.T) {
	d := testkit.Database(t)
	albums := NewAlbums(d)
	replaces(t, d, "plain", albums.SetPlains, albums.Plains,
		model.Plain{Convert: 3, Spare: 1}, model.Plain{Convert: 5, Spare: 2})
}

func TestSetWanted(t *testing.T) {
	d := testkit.Database(t)
	albums := NewAlbums(d)

	// A wanted place belongs to an album of the catalogue.
	for _, folder := range []string{"a", "b", "c", "bad"} {
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: folder}}}); err != nil {
			t.Fatal(err)
		}
	}
	replaces(t, d, "wanted", albums.SetWanted, albums.Wanted,
		model.Wanted{Path: "new/x", Rule: "r"}, model.Wanted{NoPath: true})
}

// Drop forgets search and pairing of the named folders, of all or of none.
func TestDropMatches(t *testing.T) {
	d := testkit.Database(t)
	matches := NewMatches(d)
	for _, folder := range []string{"a", "b", "bad"} {
		if err := matches.Set(model.Found{Folder: folder}); err != nil {
			t.Fatal(err)
		}
		if err := matches.SetPairing(model.Pairing{Folder: folder}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int) {
		t.Helper()
		found, err := matches.All()
		if err != nil {
			t.Fatal(err)
		}
		pairings, err := matches.Pairings()
		if err != nil {
			t.Fatal(err)
		}
		if len(found) != want || len(pairings) != want {
			t.Errorf("%d searches and %d pairings, want %d each", len(found), len(pairings), want)
		}
	}

	if err := matches.Drop([]string{"a"}); err != nil {
		t.Fatal(err)
	}
	check(2)

	failOn(t, d, "DELETE ON pairings", "OLD")
	if err := matches.Drop([]string{"b", "bad"}); err == nil {
		t.Error("no error")
	}
	check(2)
}
