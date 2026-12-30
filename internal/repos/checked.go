package repos

import (
	"database/sql"
	"time"

	"kontor/internal/model"
)

// sameFile joins a check with the file it was made of.
const sameFile = "f.folder = c.folder AND f.name = c.name AND f.size = c.size AND f.changed = c.changed"

// forgetGone deletes the rows of table whose file is gone or another one now; same joins
// it with files f. It looks first and writes only if there are some: the look takes seconds
// in a large library, and the checks of the night begin together. In one transaction with
// their lists they kept each other waiting until SQLite gave up.
func forgetGone(d *sql.DB, table, same string) error {
	old := " FROM " + table + " WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + same + ")"
	var some bool
	if err := d.QueryRow("SELECT EXISTS (SELECT 1" + old + ")").Scan(&some); err != nil || !some {
		return err
	}
	_, err := d.Exec("DELETE" + old)
	return err
}

// Unchecked returns the audio files that were not checked as they are now,
// or could not be read then (Z-02), by folder, and forgets the checks of files that are gone.
func (r *Albums) Unchecked() ([]model.AlbumFile, error) {
	if err := forgetGone(r.db, "checked AS c", sameFile); err != nil {
		return nil, err
	}
	return collect(r.db, `SELECT f.folder, f.name, f.size, f.changed FROM tracks t
		JOIN files f ON f.folder = t.folder AND f.name = t.name
		WHERE NOT EXISTS (SELECT 1 FROM checked c WHERE `+sameFile+` AND c.damage <> ?) ORDER BY f.folder, f.name`,
		[]any{model.Unread}, func(row scanner) (model.AlbumFile, error) {
			var file model.AlbumFile
			var changed int64
			if err := row.Scan(&file.Folder, &file.Name, &file.Size, &changed); err != nil {
				return file, err
			}
			file.Changed = time.Unix(0, changed)
			return file, nil
		})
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
	return grouped(r.db, "SELECT c.folder, c.name, c.damage FROM checked c JOIN files f ON "+sameFile+" WHERE c.damage <> '' ORDER BY c.folder, c.name",
		nil, func(row scanner) (string, model.Damaged, error) {
			var folder string
			var d model.Damaged
			err := row.Scan(&folder, &d.File, &d.What)
			return folder, d, err
		})
}

// Checked counts the audio files that were checked as they are now, and all
// of them.
func (r *Albums) Checked() (done, all int, err error) {
	err = r.db.QueryRow("SELECT (SELECT COUNT(*) FROM checked c JOIN files f ON "+sameFile+"), (SELECT COUNT(*) FROM tracks)").Scan(&done, &all)
	return done, all, err
}
