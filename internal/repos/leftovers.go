package repos

import "kontor/internal/model"

// SetLeftovers replaces the folders without music and their file counts.
func (r *Albums) SetLeftovers(rest map[string]int) error {
	return replace(r.db, "DELETE FROM leftovers", "INSERT INTO leftovers (folder, files) VALUES (?, ?)", rest,
		func(n int) []any { return []any{n} })
}

// Leftovers returns the folders without music and their file counts.
func (r *Albums) Leftovers() (map[string]int, error) {
	return keyed(r.db, "SELECT folder, files FROM leftovers", nil, pair[string, int])
}

// SetStrays replaces the lyrics left in folders without music.
func (r *Albums) SetStrays(strays map[string]model.Stray) error {
	return replace(r.db, "DELETE FROM strays", "INSERT INTO strays (folder, album, lyrics, taken) VALUES (?, ?, ?, ?)", strays,
		func(s model.Stray) []any { return []any{s.Album, s.Lyrics, s.Taken} })
}

// Strays returns the lyrics left in folders without music, by folder.
func (r *Albums) Strays() (map[string]model.Stray, error) {
	return keyed(r.db, "SELECT folder, album, lyrics, taken FROM strays", nil, func(row scanner) (string, model.Stray, error) {
		var folder string
		var s model.Stray
		err := row.Scan(&folder, &s.Album, &s.Lyrics, &s.Taken)
		return folder, s, err
	})
}

// SetPlains replaces the plain lyrics of the albums.
func (r *Albums) SetPlains(plains map[string]model.Plain) error {
	return replace(r.db, "DELETE FROM plain", "INSERT INTO plain (folder, convert, spare) VALUES (?, ?, ?)", plains,
		func(p model.Plain) []any { return []any{p.Convert, p.Spare} })
}

// Plains returns the plain lyrics of the albums, by folder.
func (r *Albums) Plains() (map[string]model.Plain, error) {
	return keyed(r.db, "SELECT folder, convert, spare FROM plain", nil, func(row scanner) (string, model.Plain, error) {
		var folder string
		var p model.Plain
		err := row.Scan(&folder, &p.Convert, &p.Spare)
		return folder, p, err
	})
}
