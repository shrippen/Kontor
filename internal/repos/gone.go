package repos

import (
	"context"
	"database/sql"
	"slices"
	"sync"
	"time"

	"kontor/internal/db"
)

// goneBatch is how many rows dropEach deletes at once. Then it rests as long as that took,
// at least goneRest: else it has the lock again before those who wait ask the next time.
const (
	goneBatch = 500
	goneRest  = 20 * time.Millisecond
)

// forgetting lets one table at a time be cleaned: the checks of the night begin together and
// would wait for each other at the lock of the writer, where SQLite gives up in the end.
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
// Stopped by ctx, the next run deletes the rest.
func forgetGone(ctx context.Context, d *sql.DB, table, same string) error {
	gone, err := collect(d, "SELECT folder, name"+ofGone(table, same), nil, func(row scanner) ([]any, error) {
		var folder, name string
		err := row.Scan(&folder, &name)
		return []any{folder, name}, err
	})
	if err != nil {
		return err
	}

	forgetting.Lock()
	defer forgetting.Unlock()
	return dropEach(ctx, d, dropGone(table, same), gone)
}

// dropEach runs drop with the values of each row, goneBatch rows in a transaction, and lets
// others write between two of them.
func dropEach(ctx context.Context, d *sql.DB, drop string, rows [][]any) error {
	for batch := range slices.Chunk(rows, goneBatch) {
		if ctx.Err() != nil {
			return ctx.Err() // another table was cleaned meanwhile
		}
		began := time.Now()
		if err := dropBatch(ctx, d, drop, batch); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(max(goneRest, time.Since(began))):
		}
	}
	return nil
}

// dropBatch runs drop for every row, all in one transaction.
func dropBatch(ctx context.Context, d *sql.DB, drop string, batch [][]any) error {
	return db.TxWithin(ctx, d, func(tx *sql.Tx) error {
		for _, row := range batch {
			if _, err := tx.Exec(drop, row...); err != nil {
				return err
			}
		}
		return nil
	})
}
