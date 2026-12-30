package repos

import (
	"database/sql"
	"slices"

	"kontor/internal/db"
)

// goneBatch is how many rows forgetGone deletes at once: few enough for others to write
// in between.
const goneBatch = 500

// ofGone picks the rows of table whose file is gone or another one now; same joins it with
// files f.
func ofGone(table, same string) string {
	return " FROM " + table + " WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + same + ")"
}

// dropGone deletes one row by its key, if its file is still gone.
func dropGone(table, same string) string {
	return "DELETE" + ofGone(table, same) + " AND folder = ? AND name = ?"
}

// forgetGone deletes what table keeps of files that are gone or changed. Looking for them
// takes seconds in a large library, so that is done without the lock of the writer: the
// checks of the night begin together, and SQLite gives up waiting after 5 s (#428).
func forgetGone(d *sql.DB, table, same string) error {
	type key struct{ folder, name string }
	gone, err := collect(d, "SELECT folder, name"+ofGone(table, same), nil, func(row scanner) (key, error) {
		var k key
		return k, row.Scan(&k.folder, &k.name)
	})
	if err != nil {
		return err
	}

	for batch := range slices.Chunk(gone, goneBatch) {
		err := db.Tx(d, func(tx *sql.Tx) error {
			for _, k := range batch {
				if _, err := tx.Exec(dropGone(table, same), k.folder, k.name); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
