package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// firstTracks reads the tags a path needs; lyrics, the largest by far, are left
// out, as reading them for every album took seconds.
const firstTracks = `SELECT a.folder, t.name, json_remove(g.tags, '$.LYRICS', '$.UNSYNCEDLYRICS')
	FROM albums a
	JOIN tracks t ON t.id = (SELECT min(id) FROM tracks WHERE folder = a.folder AND problem = '')
	JOIN track_tags g ON g.track_id = t.id`

// FirstTracks calls each with every album's first readable track: its file
// name and tags without lyrics.
func (r *Albums) FirstTracks(each func(folder, name string, tags model.Tags) error) error {
	rows, err := r.db.Query(firstTracks)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var folder, name, raw string
		if err := rows.Scan(&folder, &name, &raw); err != nil {
			return err
		}
		var tags model.Tags
		if err := json.Unmarshal([]byte(raw), &tags); err != nil {
			return err
		}
		if err := each(folder, name, tags); err != nil {
			return err
		}
	}
	return rows.Err()
}

// SetWanted replaces the folders the path rules want (folder: wanted).
func (r *Albums) SetWanted(wanted map[string]string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM wanted"); err != nil {
		return err
	}
	for folder, path := range wanted {
		if _, err := tx.Exec("INSERT INTO wanted (folder, path) VALUES (?, ?)", folder, path); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Wanted returns the folders the path rules want (folder: wanted).
func (r *Albums) Wanted() (map[string]string, error) {
	rows, err := r.db.Query("SELECT folder, path FROM wanted")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var folder, path string
		if err := rows.Scan(&folder, &path); err != nil {
			return nil, err
		}
		out[folder] = path
	}
	return out, rows.Err()
}
