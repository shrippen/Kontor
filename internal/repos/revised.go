package repos

import (
	"encoding/json"
	"time"

	"kontor/internal/model"
)

// DueRevised returns the release IDs of at most n albums by folder that are
// to be compared with MusicBrainz by now, the longest waiting first.
func (r *Albums) DueRevised(now time.Time, n int) (map[string]string, error) {
	rows, err := r.db.Query(`SELECT a.folder, a.release_id FROM albums a LEFT JOIN revised v ON v.folder = a.folder
		WHERE a.release_id <> '' AND ifnull(v.due, 0) <= ? ORDER BY ifnull(v.due, 0), a.folder LIMIT ?`, now.Unix(), n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var folder, release string
		if err := rows.Scan(&folder, &release); err != nil {
			return nil, err
		}
		out[folder] = release
	}
	return out, rows.Err()
}

// SetRevised keeps what MusicBrainz said otherwise of an album's release. An
// album gone or of another release meanwhile is left out.
func (r *Albums) SetRevised(folder, release string, changes []model.Revision, asked, due time.Time) error {
	if changes == nil {
		changes = []model.Revision{}
	}
	data, err := json.Marshal(changes)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`INSERT OR REPLACE INTO revised (folder, asked, due, changes)
		SELECT folder, ?, ?, ? FROM albums WHERE folder = ? AND release_id = ?`, asked.Unix(), due.Unix(), string(data), folder, release)
	return err
}

// DelayRevised has an album asked for again at a time, not before; what is
// known of it stays.
func (r *Albums) DelayRevised(folder string, due time.Time) error {
	_, err := r.db.Exec(`INSERT INTO revised (folder, asked, due, changes) SELECT folder, 0, ?, '[]' FROM albums WHERE folder = ?
		ON CONFLICT (folder) DO UPDATE SET due = excluded.due`, due.Unix(), folder)
	return err
}

// Revised returns the albums MusicBrainz differs from, by artist and title,
// without the hidden ones.
func (r *Albums) Revised() ([]model.Revised, error) {
	rows, err := r.db.Query(`SELECT a.folder, a.artist, a.title, a.release_id, v.asked, v.changes FROM revised v JOIN albums a ON a.folder = v.folder
		LEFT JOIN revised_hidden h ON h.folder = v.folder WHERE v.changes <> '[]' AND v.changes <> ifnull(h.changes, '')
		ORDER BY a.artist COLLATE NOCASE, a.title COLLATE NOCASE, a.folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Revised
	for rows.Next() {
		var v model.Revised
		var asked int64
		var changes string
		if err := rows.Scan(&v.Folder, &v.Artist, &v.Title, &v.ReleaseID, &asked, &changes); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(changes), &v.Changes); err != nil {
			return nil, err
		}
		v.Asked = time.Unix(asked, 0)
		out = append(out, v)
	}
	return out, rows.Err()
}

// HideRevised takes the differences of an album as they are out of Revised.
func (r *Albums) HideRevised(folder string) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO revised_hidden (folder, changes) SELECT folder, changes FROM revised WHERE folder = ?", folder)
	return err
}

// HiddenRevised counts the albums that differ and are hidden.
func (r *Albums) HiddenRevised() (n int, err error) {
	err = r.db.QueryRow(`SELECT COUNT(*) FROM revised v JOIN albums a ON a.folder = v.folder
		JOIN revised_hidden h ON h.folder = v.folder WHERE v.changes <> '[]' AND v.changes = h.changes`).Scan(&n)
	return n, err
}

// ShowRevised puts all hidden differences back into Revised.
func (r *Albums) ShowRevised() error {
	_, err := r.db.Exec("DELETE FROM revised_hidden")
	return err
}

// AskedRevised counts the albums that were compared, and all that can be.
func (r *Albums) AskedRevised() (done, all int, err error) {
	err = r.db.QueryRow("SELECT (SELECT COUNT(*) FROM revised WHERE asked > 0), (SELECT COUNT(*) FROM albums WHERE release_id <> '')").Scan(&done, &all)
	return done, all, err
}
