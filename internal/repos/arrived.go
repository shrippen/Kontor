package repos

import (
	"time"

	"kontor/internal/model"
)

// Arrived says when each book came in through Kontor, by the folder it has
// now; a book put there by hand is missing. The preview of an import may wait
// for days, so the time its m4b was written counts if it is later.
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
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, r.written(out)
}

// written moves each time on to when the m4b of the book was written.
func (r *Books) written(came map[string]time.Time) error {
	if len(came) == 0 {
		return nil
	}
	rows, err := r.db.Query(`SELECT b.folder, max(f.changed) FROM books b JOIN book_files f ON f.book_id = b.id
		WHERE b.library = ? AND f.name LIKE '%.m4b' AND b.folder IN (SELECT folder FROM changes WHERE library = ?) GROUP BY b.folder`,
		r.library, r.library)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var folder string
		var changed int64
		if err := rows.Scan(&folder, &changed); err != nil {
			return err
		}
		if at := time.Unix(0, changed); !came[folder].IsZero() && at.After(came[folder]) {
			came[folder] = at
		}
	}
	return rows.Err()
}
