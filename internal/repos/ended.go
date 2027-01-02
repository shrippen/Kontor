package repos

import "kontor/internal/model"

// Ended counts the changes that altered this library for good: none with all its
// steps elsewhere. An undo is one more, and like what it takes back. Steps are
// read only where the kind does not tell, as that is slow with a long history: a
// shelve stays within the inbox and the trash, so it counts only without steps;
// a picture of an artist may stay outside the library. What was retired from
// backup does not count: no library has to be read for it.
func (r *Changes) Ended() (int64, error) {
	var n int64
	err := r.db.QueryRow(`SELECT count(*) FROM changes c LEFT JOIN changes u ON u.id = c.undoes
		WHERE c.library = ? AND c.state IN (?, ?) AND instr(c.folder, ?) != 1 AND CASE
			WHEN coalesce(u.kind, c.kind) IN (?, ?, ?, ?) THEN 1
			WHEN coalesce(u.kind, c.kind) = ? THEN NOT EXISTS (SELECT 1 FROM steps WHERE change_id = c.id)
			ELSE (SELECT max(? IN (from_root, to_root)) FROM steps WHERE change_id = c.id) IS NOT 0
		END`,
		r.library, model.StateApplied, model.StateUndone, model.Place{Root: model.RootBackup}.String(),
		model.ChangeImport, model.ChangeEdit, model.ChangeText, model.ChangeMove, model.ChangeShelve, model.RootLibrary).Scan(&n)
	return n, err
}
