package repos

import "kontor/internal/model"

func putMisnamed(tx execer, folder string, t model.TrackRow) error {
	if t.Actual == model.FormatUnknown {
		return nil
	}
	_, err := tx.Exec("INSERT INTO misnamed (folder, name, format) VALUES (?, ?, ?)", folder, t.Name, t.Actual)
	return err
}

// Reread returns the albums the next scan reads though their files are as
// they were.
func (r *Albums) Reread() ([]string, error) { return r.folders("SELECT folder FROM reread") }

// Misnamed returns, per album, the files whose extension does not fit their
// content (#288).
func (r *Albums) Misnamed() (map[string][]model.Misnamed, error) {
	rows, err := r.db.Query("SELECT folder, name, format FROM misnamed ORDER BY folder, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.Misnamed{}
	for rows.Next() {
		var folder string
		var one model.Misnamed
		if err := rows.Scan(&folder, &one.File, &one.Format); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], one)
	}
	return out, rows.Err()
}
