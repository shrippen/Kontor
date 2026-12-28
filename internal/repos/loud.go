package repos

import (
	"database/sql"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Loudless returns the folders of the albums that lack loudness tags (Z-04).
func (r *Albums) Loudless() ([]string, error) {
	return r.folders("SELECT folder FROM loudless ORDER BY folder")
}

// SetNoLoudness keeps which files of a folder were measured and cannot get a
// loudness, in place of those kept before.
func (r *Albums) SetNoLoudness(folder string, files []model.TrackRow, why []model.NoValue) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM no_loudness WHERE folder = ?", folder); err != nil {
			return err
		}
		for i, file := range files {
			if why[i] == "" {
				continue
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO no_loudness (folder, name, size, changed, why) VALUES (?, ?, ?, ?, ?)",
				folder, file.Name, file.Size, file.Changed.UnixNano(), why[i]); err != nil {
				return err
			}
		}
		return nil
	})
}

// NoLoudness returns those files that are still the same, by folder and name.
func (r *Albums) NoLoudness() (map[string]map[string]model.NoValue, error) {
	out := map[string]map[string]model.NoValue{}
	err := eachRow(r.db, "SELECT c.folder, c.name, c.why FROM no_loudness c JOIN files f ON "+sameFile, nil, func(row scanner) error {
		var folder, name string
		var why model.NoValue
		if err := row.Scan(&folder, &name, &why); err != nil {
			return err
		}
		if out[folder] == nil {
			out[folder] = map[string]model.NoValue{}
		}
		out[folder][name] = why
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
