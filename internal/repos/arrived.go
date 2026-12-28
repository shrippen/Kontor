package repos

import (
	"time"

	"kontor/internal/model"
)

// Arrived says when each book came in through Kontor, by the folder it has
// now; a book put there by hand is missing. The time is that of its import:
// what alters its files later, as tagging, does not bring it in again.
func (r *Books) Arrived() (map[string]time.Time, error) {
	out := map[string]time.Time{}
	err := eachRow(r.db, "SELECT kind, folder, replaces, created FROM changes WHERE library = ? AND state = ? AND kind IN (?, ?) ORDER BY id",
		[]any{r.library, model.StateApplied, model.ChangeImport, model.ChangeMove}, func(row scanner) error {
			var kind model.ChangeKind
			var folder, from string
			var created int64
			if err := row.Scan(&kind, &folder, &from, &created); err != nil {
				return err
			}
			came, known := time.Unix(created, 0), true
			if kind == model.ChangeMove {
				came, known = out[from]
				delete(out, from)
			}
			if known {
				out[folder] = came
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}
