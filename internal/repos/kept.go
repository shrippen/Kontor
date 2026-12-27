package repos

import (
	"database/sql"

	"kontor/internal/db"
)

// Kept returns the tags of an album that nothing from MusicBrainz may write.
func (r *Albums) Kept(folder string) ([]string, error) {
	return r.folders("SELECT tag FROM kept_fields WHERE folder = ? ORDER BY tag", folder)
}

// KeptAll returns the protected tags of all albums, by folder.
func (r *Albums) KeptAll() (map[string][]string, error) {
	rows, err := r.db.Query("SELECT folder, tag FROM kept_fields")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var folder, tag string
		if err := rows.Scan(&folder, &tag); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], tag)
	}
	return out, rows.Err()
}

// Keep protects a tag of the album in a folder.
func (r *Albums) Keep(folder, tag string) error {
	_, err := r.db.Exec(`INSERT OR REPLACE INTO kept_fields (folder, tag, release_id)
		VALUES (?, ?, ifnull((SELECT release_id FROM albums WHERE folder = ?), ''))`, folder, tag, folder)
	return err
}

// Unkeep lets a tag of the album be written again.
func (r *Albums) Unkeep(folder, tag string) error {
	_, err := r.db.Exec("DELETE FROM kept_fields WHERE folder = ? AND tag = ?", folder, tag)
	return err
}

// notRemoved leaves out a folder that a removal of a double album emptied, as
// long as it can be taken back and nothing was put there since: its protected
// tags wait for it and do not go to the copy that stayed.
const notRemoved = `NOT EXISTS (SELECT 1 FROM changes c JOIN steps s ON s.change_id = c.id
	WHERE c.library = '' AND c.kind = 'remove' AND c.state = 'applied'
	AND substr(s.from_rel, 1, length(kept_fields.folder) + 1) = kept_fields.folder || '/'
	AND NOT EXISTS (SELECT 1 FROM changes n JOIN steps t ON t.change_id = n.id
		WHERE n.library = '' AND n.id > c.id AND n.kind <> 'undo' AND n.state = 'applied' AND t.to_root = 'library'
		AND substr(t.to_rel, 1, length(kept_fields.folder) + 1) = kept_fields.folder || '/'))`

// FollowKept moves the protected tags of a folder that holds no album any
// more to the one album of the same release, and notes the release each
// album has now. Call it once the catalogue is read.
func (r *Albums) FollowKept() error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE OR IGNORE kept_fields SET folder =
				(SELECT folder FROM albums a WHERE a.release_id = kept_fields.release_id)
			WHERE release_id <> '' AND folder NOT IN (SELECT folder FROM albums) AND ` + notRemoved + `
				AND (SELECT COUNT(*) FROM albums a WHERE a.release_id = kept_fields.release_id) = 1`); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE kept_fields SET release_id = a.release_id FROM albums a
			WHERE a.folder = kept_fields.folder AND a.release_id <> ''`)
		return err
	})
}
