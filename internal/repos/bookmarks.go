package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Mark notes books that are not to be taken in by themselves, all at once, and forgets
// those last seen before a time.
func (r *WaitingBooks) Mark(list []model.MarkedBook, before time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, one := range list {
			if _, err := tx.Exec("INSERT OR REPLACE INTO book_marks (asin, name, size, why, seen) VALUES (?, ?, ?, ?, ?)", one.ASIN, one.Name, one.Size, one.Why, one.Seen.Unix()); err != nil {
				return err
			}
		}
		_, err := tx.Exec("DELETE FROM book_marks WHERE seen < ?", before.Unix())
		return err
	})
}

// Marked returns what is marked with one of these ASINs, or for files without one with
// one of these names.
func (r *WaitingBooks) Marked(asins, names []string) ([]model.MarkedBook, error) {
	first, _ := json.Marshal(asins) // strings
	second, _ := json.Marshal(names)
	rows, err := r.db.Query(`SELECT asin, name, size, why, seen FROM book_marks WHERE asin <> '' AND asin IN (SELECT value FROM json_each(?))
		OR asin = '' AND name IN (SELECT value FROM json_each(?))`, string(first), string(second))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.MarkedBook
	for rows.Next() {
		var one model.MarkedBook
		var seen int64
		if err := rows.Scan(&one.ASIN, &one.Name, &one.Size, &one.Why, &seen); err != nil {
			return nil, err
		}
		one.Seen = time.Unix(seen, 0)
		out = append(out, one)
	}
	return out, rows.Err()
}
