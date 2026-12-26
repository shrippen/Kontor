package repos

import "kontor/internal/model"

// Drop removes a change that was only planned, with its steps; one that began
// stays.
func (r *Changes) Drop(id int64) error {
	_, err := r.db.Exec("DELETE FROM changes WHERE id = ? AND state = ?", id, model.StatePlanned)
	return err
}
