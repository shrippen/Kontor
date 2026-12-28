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
	return grouped(r.db, "SELECT folder, name, format FROM misnamed ORDER BY folder, name",
		nil, func(row scanner) (string, model.Misnamed, error) {
			var folder string
			var one model.Misnamed
			err := row.Scan(&folder, &one.File, &one.Format)
			return folder, one, err
		})
}
