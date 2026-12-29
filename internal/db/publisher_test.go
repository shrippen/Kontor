package db

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// A database that read its books before subtitle and publisher reads them once
// more; a draft of then says nothing of the two.
func TestOpenOldPublisher(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0086_publisher.sql")
	for _, s := range []string{
		`INSERT INTO books (library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio,
			broken, color, chapters_read, again, desc_other, author_from, title_from, said, description)
			VALUES ('b', 'A', 'A', '', '', '', '', '', '', '', 0, 'm4b', 1, 0, '', 1, 0, 0, 'tags', 'tags', '[]', '')`,
		`INSERT INTO waiting_books (folder, library, entry, problem, draft) VALUES ('auto/b/A', 'b',
			'{"Files":[{"Name":"a.m4b","Said":{"Title":"A"}}]}', '', '{"Title":"A","Subtitle":"","Publisher":""}')`,
		`INSERT INTO waiting_books (folder, library, entry, problem, draft) VALUES ('auto/b/B', 'b', '{}', '', '')`} {
		if _, err := old.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var said, draft string
	var heard sql.NullString
	if err := d.QueryRow("SELECT said FROM books").Scan(&said); err != nil || said != "" {
		t.Errorf("said %q %v", said, err)
	}
	if err := d.QueryRow("SELECT draft, json_extract(entry, '$.Files[0].Said') FROM waiting_books WHERE folder = 'auto/b/A'").Scan(&draft, &heard); err != nil || draft != `{"Title":"A"}` || heard.Valid {
		t.Errorf("draft %q, said %v %v", draft, heard, err)
	}
	if err := d.QueryRow("SELECT draft FROM waiting_books WHERE folder = 'auto/b/B'").Scan(&draft); err != nil || draft != "" {
		t.Errorf("no draft: %q %v", draft, err)
	}
}
