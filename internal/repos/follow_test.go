package repos

import (
	"slices"
	"testing"

	"kontor/internal/testkit"
)

// Tables with a folder that a move leaves alone, and why.
var staying = map[string][]string{
	"read anew from the files": {"album_artists", "albums", "bare_files", "covers", "files", "foreign_files", "leftovers", "loudless", "misnamed", "reread", "side_lyrics", "strays", "tracks", "wanted"},
	"of the inbox":             {"downloads", "hits", "inbox_covers", "matches", "pairings"},
	"of the audiobooks":        {"books", "original_checks", "waiting_books", "waiting_covers"},
	// The history follows where it is stored; a move plan names where it was.
	"history": {"changes", "moves"},
}

// Every table that names an album by its folder, or as the owner of a row,
// follows a move or says why not: a new one must not be forgotten (S-03).
func TestFollowKnowsTables(t *testing.T) {
	rows, err := testkit.Database(t).Query(`SELECT DISTINCT t.name FROM sqlite_master t JOIN pragma_table_info(t.name) c
		WHERE t.type = 'table' AND c.name IN ('folder', 'owner') ORDER BY t.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	known := slices.Concat(byFolder, byFile, byOwner, []string{"revised"})
	for _, tables := range staying {
		known = append(known, tables...)
	}
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(known, table) {
			t.Errorf("a move forgets the table %q: see follow.go", table)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
}
