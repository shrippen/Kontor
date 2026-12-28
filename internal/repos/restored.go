package repos

import (
	"kontor/internal/db"
	"kontor/internal/model"
)

// Restored returns the numbers of the changes a restored copy left open, see
// model.NoteRestored.
func (r *Changes) Restored() ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE library = ? AND state = ? AND note = ? ORDER BY id", r.library, model.StateStuck, model.NoteRestored)
}

// ForgetEnd leaves open when a change ended.
func (r *Changes) ForgetEnd(id int64) error {
	_, err := r.db.Exec("UPDATE changes SET ended = 0 WHERE id = ?", id)
	return err
}

// Resting says whether nothing may be taken in without the owner, in any library.
func (r *Changes) Resting() (is bool, err error) {
	err = r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM meta WHERE name = ?)", db.MetaResting).Scan(&is)
	return is, err
}

// EndRest ends that.
func (r *Changes) EndRest() error {
	_, err := r.db.Exec("DELETE FROM meta WHERE name = ?", db.MetaResting)
	return err
}
