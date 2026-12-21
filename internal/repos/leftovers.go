package repos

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
