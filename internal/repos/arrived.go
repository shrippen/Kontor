package repos

import (
	"time"

	"kontor/internal/model"
)

// Arrived says when each book came in through Kontor, by the folder it has
// now; a book put there by hand is missing. The time is that of its import:
// what alters its files later, as tagging, does not bring it in again.
func (r *Books) Arrived() (map[string]time.Time, error) {
	rows, err := r.db.Query("SELECT kind, folder, replaces, created FROM changes WHERE library = ? AND state = ? AND kind IN (?, ?) ORDER BY id",
		r.library, model.StateApplied, model.ChangeImport, model.ChangeMove)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]time.Time{}
	for rows.Next() {
		var kind model.ChangeKind
		var folder, from string
		var created int64
		if err := rows.Scan(&kind, &folder, &from, &created); err != nil {
			return nil, err
		}
		came, known := time.Unix(created, 0), true
		if kind == model.ChangeMove {
			came, known = out[from]
			delete(out, from)
		}
		if known {
			out[folder] = came
		}
	}
	return out, rows.Err()
}
