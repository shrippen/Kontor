package db

import (
	"path/filepath"
	"testing"
)

// The migration for files of 2 GiB and more has the next scan read again what
// holds one, also if no error was kept, and only that (#390). What the owner entered
// for a waiting book stays.
func TestOpenOldLarge(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kontor.db")
	old := openAt(t, path, "0084_large_files.sql")
	for _, query := range []string{
		`INSERT INTO books (id, library, folder, title, authors, narrators, series, part, year, asin, language, length_ms, format, audio, broken, color, chapters_read, again, description) VALUES
			(1, 'B', 'large', '', '', '', '', '', '', '', '', 0, 'm4b', 1, 1, '', 1, 0, ''),
			(2, 'B', 'silent', '', '', '', '', '', '', '', '', 0, 'wav', 1, 0, '', 1, 0, ''),
			(3, 'B', 'small', '', '', '', '', '', '', '', '', 0, 'm4b', 1, 1, '', 1, 0, '')`,
		`INSERT INTO book_files (book_id, name, size, changed, problem) VALUES
			(1, 'x.m4b', 2147483648, 5, 'invalid file'), (2, 'x.wav', 2147483648, 5, ''), (3, 'x.m4b', 2147483647, 5, 'invalid file')`,
		`INSERT INTO waiting_books (folder, library, entry, problem, draft) VALUES
			('auto/B/large', 'B', '{"Again":false,"Files":[{"Name":"cover.jpg","Size":9,"Problem":""},{"Name":"x.m4b","Size":2147483648,"Problem":""}]}', 'broken', '{"Title":"Fog"}'),
			('auto/B/small', 'B', '{"Again":false,"Files":[{"Name":"x.m4b","Size":9,"Problem":"invalid file"}]}', 'broken', ''),
			('auto/B/none', 'B', '{"Again":false,"Files":null}', 'odd', '')`,
		"INSERT INTO albums (folder, artist, title, comment, year, original_year, type, label, country, genre, release_id, codec, cover, length_ms, tracks, expected, lyrics, problems) VALUES ('large', '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0), ('small', '', '', '', 0, 0, '', '', '', '', '', '', '', 0, 1, 0, 0, 0)",
		"INSERT INTO files (folder, name, size, changed) VALUES ('large', '1.wav', 3000000000, 5), ('large', '2.wav', 3000000000, 5), ('small', '1.wav', 1, 5)",
		"DELETE FROM reread",
		"INSERT INTO originals (name, loose, problem) VALUES ('Fog', 0, '')",
		`INSERT INTO original_files (original, number, name, size, changed, touched, length_ms, estimated, said, problem) VALUES
			('Fog', 0, '1.mp3', 2147483648, 5, 5, 0, 0, '', ''), ('Fog', 1, '2.mp3', 9, 5, 5, 1, 0, '', '')`,
	} {
		if _, err := old.Exec(query); err != nil {
			t.Fatal(query, err)
		}
	}
	old.Close()

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for query, want := range map[string]string{
		"SELECT group_concat(folder) FROM (SELECT folder FROM books WHERE again = 1 ORDER BY folder)": "large,silent",
		"SELECT group_concat(folder) FROM reread":                                                     "large",
		"SELECT group_concat(folder) FROM waiting_books WHERE json_type(entry, '$.Again') = 'true'":   "auto/B/large",
		"SELECT group_concat(name) FROM original_files WHERE touched <> 5":                            "1.mp3",
		"SELECT draft FROM waiting_books WHERE folder = 'auto/B/large'":                               `{"Title":"Fog"}`,
		"SELECT entry ->> '$.Files[1].Name' FROM waiting_books WHERE folder = 'auto/B/large'":         "x.m4b",
	} {
		var got string
		if err := d.QueryRow(query).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %q %v, want %q", query, got, err, want)
		}
	}
}
