package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Mark notes files of books that are not to be taken in by themselves, and forgets those
// last seen before a time.
func (r *WaitingBooks) Mark(files []model.MarkedFile, before time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, f := range files {
			if _, err := tx.Exec("INSERT OR REPLACE INTO book_marks (name, size, asin, why, seen) VALUES (?, ?, ?, ?, ?)", f.Name, f.Size, f.ASIN, f.Why, f.Seen.Unix()); err != nil {
				return err
			}
		}
		_, err := tx.Exec("DELETE FROM book_marks WHERE seen < ?", before.Unix())
		return err
	})
}

// Marked returns the marked files with one of these names.
func (r *WaitingBooks) Marked(names []string) ([]model.MarkedFile, error) {
	list, err := json.Marshal(names)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query("SELECT name, size, asin, why, seen FROM book_marks WHERE name IN (SELECT value FROM json_each(?))", string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.MarkedFile
	for rows.Next() {
		var one model.MarkedFile
		var seen int64
		if err := rows.Scan(&one.Name, &one.Size, &one.ASIN, &one.Why, &seen); err != nil {
			return nil, err
		}
		one.Seen = time.Unix(seen, 0)
		out = append(out, one)
	}
	return out, rows.Err()
}
