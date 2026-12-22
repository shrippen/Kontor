package repos

import (
	"database/sql"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// sameFile joins a check with the file it was made of.
const sameFile = "f.folder = c.folder AND f.name = c.name AND f.size = c.size AND f.changed = c.changed"

// Unchecked returns the audio files that were not checked as they are now,
// or could not be read then (Z-02), by folder, and forgets the checks of files that are gone.
func (r *Albums) Unchecked() ([]model.AlbumFile, error) {
	var out []model.AlbumFile
	err := db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM checked AS c WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + sameFile + ")"); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT f.folder, f.name, f.size, f.changed FROM tracks t
			JOIN files f ON f.folder = t.folder AND f.name = t.name
			WHERE NOT EXISTS (SELECT 1 FROM checked c WHERE `+sameFile+` AND c.damage <> ?) ORDER BY f.folder, f.name`, model.Unread)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var file model.AlbumFile
			var changed int64
			if err := rows.Scan(&file.Folder, &file.Name, &file.Size, &changed); err != nil {
				return err
			}
			file.Changed = time.Unix(0, changed)
			out = append(out, file)
		}
		return rows.Err()
	})
	return out, err
}

// SetChecked keeps what the check of a file found.
func (r *Albums) SetChecked(file model.AlbumFile, found model.Damage) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO checked (folder, name, size, changed, damage) VALUES (?, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), found)
	return err
}

// Damaged returns the files found damaged that are still the same, by
// folder.
func (r *Albums) Damaged() (map[string][]model.Damaged, error) {
	rows, err := r.db.Query("SELECT c.folder, c.name, c.damage FROM checked c JOIN files f ON " + sameFile + " WHERE c.damage <> '' ORDER BY c.folder, c.name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.Damaged{}
	for rows.Next() {
		var folder string
		var d model.Damaged
		if err := rows.Scan(&folder, &d.File, &d.What); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], d)
	}
	return out, rows.Err()
}

// Checked counts the audio files that were checked as they are now, and all
// of them.
func (r *Albums) Checked() (done, all int, err error) {
	err = r.db.QueryRow("SELECT (SELECT COUNT(*) FROM checked c JOIN files f ON "+sameFile+"), (SELECT COUNT(*) FROM tracks)").Scan(&done, &all)
	return done, all, err
}
