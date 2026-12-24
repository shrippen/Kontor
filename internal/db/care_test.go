package db

import (
	"path/filepath"
	"testing"
)

// Of a database at 0043 the books with a desc.txt are read once more; the
// others, and what is known of all, stay.
func TestOpenOldBooks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0044_book_care.sql")
	for folder, file := range map[string]string{"Fog": "Desc.TXT", "Sea": "reader.txt"} {
		res, err := old.Exec(`INSERT INTO books (library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio, broken, color, chapters_read, again, description)
			VALUES ('novels', ?1, ?1, '', '', '', '', '', '', '', 0, 'm4b', 1, 0, '', 1, 0, 'Wet.')`, folder)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := old.Exec("INSERT INTO book_files (book_id, name, size, changed, problem) VALUES (?, ?, 1, 1, '')", id, file); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var again string
	var kept int
	if err := d.QueryRow("SELECT group_concat(folder) FILTER (WHERE again), count(*) FILTER (WHERE description = 'Wet.' AND NOT desc_other) FROM books").Scan(&again, &kept); err != nil || again != "Fog" || kept != 2 {
		t.Errorf("read again: %q, %d kept, %v", again, kept, err)
	}
}

// Of a database at 0044 nobody knows whose the author and the title are.
func TestOpenOldSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0045_book_source.sql")
	_, err := old.Exec(`INSERT INTO books (library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio, broken, color, chapters_read, again, description)
		VALUES ('novels', 'Ann/Fog', 'Fog', 'Ann', '', '', '', '', '', '', 0, 'm4b', 1, 0, '', 1, 0, '')`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var got string
	if err := d.QueryRow("SELECT authors || '|' || title || '|' || author_from || '|' || title_from FROM books").Scan(&got); err != nil || got != "Ann|Fog||" {
		t.Errorf("%q, %v", got, err)
	}
}

// A change of a database at 0045 is of no run.
func TestOpenOldRun(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0046_change_run.sql")
	if _, err := old.Exec("INSERT INTO changes (library, kind, title, folder, state, created, origin, replaces, joins) VALUES ('novels', 'move', 'Fog', 'Ann/Fog', 'applied', 1, 'owner', 'Ann/x', '')"); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	run := -1
	if err := d.QueryRow("SELECT run FROM changes WHERE replaces = 'Ann/x'").Scan(&run); err != nil || run != 0 {
		t.Errorf("%d, %v", run, err)
	}
}

// Of a database at 0046 nobody knows which ASIN each file of a waiting book names.
func TestOpenOldWaiting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0047_book_auto.sql")
	if _, err := old.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) VALUES ('auto/a/Fog', 'novels', '{"Title":"Fog","Again":false}', '')`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO books (library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio, broken, color, chapters_read, again, description, desc_other, author_from, title_from)
		VALUES ('novels', 'Ann/Fog', 'Fog', 'Ann', '', '', '', '', '', '', 1, 'm4b', 1, 0, '', 1, 0, '', 0, 'tags', 'tags')`); err != nil {
		t.Fatal(err)
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	said := "?"
	if err := d.QueryRow("SELECT said FROM books").Scan(&said); err != nil || said != "" {
		t.Errorf("a book names %q, %v", said, err)
	}
	var entry, auto string
	if err := d.QueryRow("SELECT entry, auto FROM waiting_books").Scan(&entry, &auto); err != nil || entry != `{"Title":"Fog","Again":true}` || auto != "" {
		t.Errorf("%s %q %v", entry, auto, err)
	}
}
