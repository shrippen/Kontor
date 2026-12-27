package repos

import "kontor/internal/model"

// Trashed returns the changes of all libraries that put files in a trash,
// newest first. A preview is left out: it moved nothing.
func (r *Changes) Trashed() ([]model.Trashed, error) {
	rows, err := r.db.Query(`SELECT c.id, c.library, c.kind, c.state, c.replaces <> '', s.from_root = ?, s.to_rel
		FROM changes c JOIN steps s ON s.change_id = c.id
		WHERE s.to_root = ? AND s.from_root <> ? AND c.state <> ? ORDER BY c.id DESC, s.seq`,
		model.RootBackup, model.RootTrash, model.RootTrash, model.StatePlanned)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Trashed
	for rows.Next() {
		var one model.Trashed
		var file string
		if err := rows.Scan(&one.ID, &one.Library, &one.Kind, &one.State, &one.Replaced, &one.Retired, &file); err != nil {
			return nil, err
		}
		if last := len(out) - 1; last < 0 || out[last].ID != one.ID {
			out = append(out, one)
		}
		out[len(out)-1].Files = append(out[len(out)-1].Files, file)
	}
	return out, rows.Err()
}
