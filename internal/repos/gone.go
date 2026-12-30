package repos

import (
	"database/sql"
	"slices"
	"sync"
	"time"

	"kontor/internal/db"
)

// goneBatch is how many rows forgetGone deletes at once. Then it rests as long as that took,
// at least goneRest: else it has the lock again before those who wait ask the next time.
const (
	goneBatch = 500
	goneRest  = 20 * time.Millisecond
)

// forgetting lets one table at a time be cleaned: the checks of the night begin together and
// would wait for each other at the lock of the writer, where SQLite gives up after 5 s.
var forgetting sync.Mutex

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
// takes seconds in a large library, so that is done without the lock of the writer (#428).
func forgetGone(d *sql.DB, table, same string) error {
	gone, err := collect(d, "SELECT folder, name"+ofGone(table, same), nil, func(row scanner) (goneKey, error) {
		var k goneKey
		return k, row.Scan(&k.folder, &k.name)
	})
	if err != nil {
		return err
	}

	forgetting.Lock()
	defer forgetting.Unlock()
	for batch := range slices.Chunk(gone, goneBatch) {
		began := time.Now()
		if err := dropBatch(d, dropGone(table, same), batch); err != nil {
			return err
		}
		time.Sleep(max(goneRest, time.Since(began)))
	}
	return nil
}

// goneKey is the key of a row whose file is gone.
type goneKey struct{ folder, name string }

// dropBatch runs drop for every key, all in one transaction.
func dropBatch(d *sql.DB, drop string, batch []goneKey) error {
	return db.Tx(d, func(tx *sql.Tx) error {
		for _, k := range batch {
			if _, err := tx.Exec(drop, k.folder, k.name); err != nil {
				return err
			}
		}
		return nil
	})
}
