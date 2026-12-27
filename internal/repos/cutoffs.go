package repos

import (
	"database/sql"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// sameCut joins a measure with the file it was made of.
const sameCut = "f.folder = c.folder AND f.name = c.name AND f.size = c.size AND f.changed = c.changed"

// Uncut returns the audio files without a measure of where their highs stop as
// they are now (Z-10), by folder, with codec and rate and the length, and
// forgets the measures of files that are gone.
func (r *Albums) Uncut() ([]model.SongFile, error) {
	var out []model.SongFile
	err := db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM cutoffs AS c WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + sameCut + ")"); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT f.folder, f.name, f.size, f.changed, t.codec, t.sample_rate, t.length_ms FROM tracks t
			JOIN files f ON f.folder = t.folder AND f.name = t.name
			WHERE NOT EXISTS (SELECT 1 FROM cutoffs c WHERE ` + sameCut + `) ORDER BY f.folder, f.name`)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var s model.SongFile
			var changed, ms int64
			if err := rows.Scan(&s.Folder, &s.Name, &s.Size, &changed, &s.Codec, &s.SampleRate, &ms); err != nil {
				return err
			}
			s.Length, s.Changed = time.Duration(ms)*time.Millisecond, time.Unix(0, changed)
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

// SetCutoff keeps the measure of a file.
func (r *Albums) SetCutoff(file model.AlbumFile, found model.Cutoff) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO cutoffs (folder, name, size, changed, hz, drop_db, rest_db) VALUES (?, ?, ?, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), found.Hz, found.Drop, found.Rest)
	return err
}

// Cutoffs returns the measures of the files that are still the same, by folder.
func (r *Albums) Cutoffs() (map[string][]model.Cutoff, error) {
	rows, err := r.db.Query("SELECT c.folder, c.hz, c.drop_db, c.rest_db FROM cutoffs c JOIN files f ON " + sameCut)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.Cutoff{}
	for rows.Next() {
		var folder string
		var c model.Cutoff
		if err := rows.Scan(&folder, &c.Hz, &c.Drop, &c.Rest); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], c)
	}
	return out, rows.Err()
}

// HideFake keeps an album off the list of those made from lossy files.
func (r *Albums) HideFake(folder string) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO fake_hidden (folder) VALUES (?)", folder)
	return err
}

// HiddenFakes are the albums the owner hid there.
func (r *Albums) HiddenFakes() (map[string]bool, error) {
	rows, err := r.db.Query("SELECT folder FROM fake_hidden")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out[folder] = true
	}
	return out, rows.Err()
}

// ShowFakes brings all hidden albums back.
func (r *Albums) ShowFakes() error {
	_, err := r.db.Exec("DELETE FROM fake_hidden")
	return err
}
