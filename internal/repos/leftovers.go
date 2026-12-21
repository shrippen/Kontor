package repos

import "kontor/internal/model"

// SetLeftovers replaces the folders without music and their file counts.
func (r *Albums) SetLeftovers(rest map[string]int) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM leftovers"); err != nil {
		return err
	}
	for folder, n := range rest {
		if _, err := tx.Exec("INSERT INTO leftovers (folder, files) VALUES (?, ?)", folder, n); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Leftovers returns the folders without music and their file counts.
func (r *Albums) Leftovers() (map[string]int, error) {
	rows, err := r.db.Query("SELECT folder, files FROM leftovers")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var folder string
		var n int
		if err := rows.Scan(&folder, &n); err != nil {
			return nil, err
		}
		out[folder] = n
	}
	return out, rows.Err()
}

// SetStrays replaces the lyrics left in folders without music.
func (r *Albums) SetStrays(strays map[string]model.Stray) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM strays"); err != nil {
		return err
	}
	for folder, s := range strays {
		if _, err := tx.Exec("INSERT INTO strays (folder, album, lyrics, taken) VALUES (?, ?, ?, ?)",
			folder, s.Album, s.Lyrics, s.Taken); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Strays returns the lyrics left in folders without music, by folder.
func (r *Albums) Strays() (map[string]model.Stray, error) {
	rows, err := r.db.Query("SELECT folder, album, lyrics, taken FROM strays")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Stray{}
	for rows.Next() {
		var folder string
		var s model.Stray
		if err := rows.Scan(&folder, &s.Album, &s.Lyrics, &s.Taken); err != nil {
			return nil, err
		}
		out[folder] = s
	}
	return out, rows.Err()
}

// SetPlains replaces the plain lyrics of the albums.
func (r *Albums) SetPlains(plains map[string]model.Plain) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM plain"); err != nil {
		return err
	}
	for folder, p := range plains {
		if _, err := tx.Exec("INSERT INTO plain (folder, convert, spare) VALUES (?, ?, ?)", folder, p.Convert, p.Spare); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Plains returns the plain lyrics of the albums, by folder.
func (r *Albums) Plains() (map[string]model.Plain, error) {
	rows, err := r.db.Query("SELECT folder, convert, spare FROM plain")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Plain{}
	for rows.Next() {
		var folder string
		var p model.Plain
		if err := rows.Scan(&folder, &p.Convert, &p.Spare); err != nil {
			return nil, err
		}
		out[folder] = p
	}
	return out, rows.Err()
}
