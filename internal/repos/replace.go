package repos

import (
	"database/sql"

	"kontor/internal/db"
)

// replace empties a table and fills it anew, all or nothing. insert takes the
// key first (a folder, a name), then what rest makes of its value.
func replace[V any](d *sql.DB, empty, insert string, rows map[string]V, rest func(V) []any) error {
	return db.Tx(d, func(tx *sql.Tx) error {
		if _, err := tx.Exec(empty); err != nil {
			return err
		}
		for key, v := range rows {
			if _, err := tx.Exec(insert, append([]any{key}, rest(v)...)...); err != nil {
				return err
			}
		}
		return nil
	})
}
