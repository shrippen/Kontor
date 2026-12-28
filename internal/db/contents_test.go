package db

import (
	"path/filepath"
	"testing"
)

// A database at 0080 loses what changes that are over wrote, and what previews
// would write that a newer one took the place of; the rest stays.
func TestOpenOldPictures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0081_old_contents.sql")
	run := func(query string, args ...any) {
		t.Helper()
		if _, err := old.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []struct{ kind, state, origin, folder, source string }{
		{"import", "applied", "owner", "A", "auto/A"},
		{"import", "failed", "owner", "B", "auto/B"},
		{"import", "undone", "owner", "C", "auto/C"},
		{"import", "planned", "owner", "D", "auto/D"}, // 4: superseded by 5
		{"import", "planned", "owner", "D2", "auto/D"},
		{"import", "stuck", "owner", "E", "auto/E"},   // 6
		{"import", "planned", "owner", "F", "auto/F"}, // 7: the next is Kontor's own
		{"import", "planned", "auto", "F", "auto/F"},
		{"picture", "planned", "owner", "G", "x"}, // 9: superseded by 10
		{"picture", "planned", "owner", "G", "y"},
		{"import", "planned", "owner", "G", "auto/G"},
	} {
		id := i + 1
		run("INSERT INTO changes (id, kind, title, folder, state, origin, created) VALUES (?, ?, 'T', ?, ?, ?, 1)", id, c.kind, c.folder, c.state, c.origin)
		run("INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after) VALUES (?, 0, 'write', 'inbox', ?, 'library', 'x', 's', '{}', '{}')", id, c.source)
		run("INSERT INTO contents (change_id, seq, data) VALUES (?, 0, 'picture')", id)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var kept string
	if err := d.QueryRow("SELECT group_concat(change_id, ' ') FROM (SELECT change_id FROM contents ORDER BY change_id)").Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if want := "5 6 7 8 10 11"; kept != want {
		t.Errorf("kept %s, want %s", kept, want)
	}
}
