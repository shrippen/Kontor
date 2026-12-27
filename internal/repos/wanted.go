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

// SetWanted replaces where the path rules want albums (by folder).
func (r *Albums) SetWanted(wanted map[string]model.Wanted) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec("DELETE FROM wanted"); err != nil {
		return err
	}
	for folder, w := range wanted {
		if _, err := tx.Exec("INSERT INTO wanted (folder, path, rule) VALUES (?, ?, ?)", folder, w.Path, w.Rule); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Wanted returns where the path rules want albums (by folder); an album
// missing wants to stay where it is.
func (r *Albums) Wanted() (map[string]model.Wanted, error) {
	rows, err := r.db.Query("SELECT folder, path, rule FROM wanted")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Wanted{}
	for rows.Next() {
		var folder, path, rule string
		if err := rows.Scan(&folder, &path, &rule); err != nil {
			return nil, err
		}
		out[folder] = model.Wanted{Path: path, NoPath: path == "", Rule: rule}
	}
	return out, rows.Err()
}

// Added returns when each album was taken in, in seconds since 1970, by folder.
func (r *Albums) Added() (map[string]int64, error) {
	rows, err := r.db.Query("SELECT folder, added FROM album_notes")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int64{}
	for rows.Next() {
		var folder string
		var added int64
		if err := rows.Scan(&folder, &added); err != nil {
			return nil, err
		}
		out[folder] = added
	}
	return out, rows.Err()
}
