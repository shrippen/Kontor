package repos

import (
	"database/sql"
	"encoding/json"
	"errors"

	"kontor/internal/db"
	"kontor/internal/model"
)

// WaitingBooks keeps the audiobooks of the inbox, of all libraries.
type WaitingBooks struct{ db *sql.DB }

// NewWaitingBooks returns the store on d.
func NewWaitingBooks(d *sql.DB) *WaitingBooks { return &WaitingBooks{db: d} }

const waitingCols = "folder, library, entry, problem, draft, work, plan"

// All returns every book that waits, by its folder.
func (r *WaitingBooks) All() ([]model.WaitingBook, error) {
	rows, err := r.db.Query("SELECT " + waitingCols + " FROM waiting_books ORDER BY folder")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.WaitingBook
	for rows.Next() {
		book, err := scanWaiting(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, book)
	}
	return out, rows.Err()
}

// Get returns the book of a folder, or ErrNoBook.
func (r *WaitingBooks) Get(folder string) (model.WaitingBook, error) {
	book, err := scanWaiting(r.db.QueryRow("SELECT "+waitingCols+" FROM waiting_books WHERE folder = ?", folder))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoBook
	}
	return book, err
}

// Preview says what becomes of the preview of a book that is read again.
type Preview string

const (
	KeepPreview Preview = "keep"
	DropPreview Preview = "drop" // its files changed
)

// Put stores what the files of a book say. The draft stays.
func (r *WaitingBooks) Put(book model.WaitingBook, preview Preview) error {
	entry, err := json.Marshal(book.BookEntry)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) VALUES (?1, ?2, ?3, ?4)
		ON CONFLICT (folder) DO UPDATE SET library = ?2, entry = ?3, problem = ?4,
			work = iif(?5 = 'keep', work, ''), plan = iif(?5 = 'keep', plan, 0)`,
		book.Folder, book.Library, string(entry), book.Problem, preview)
	return err
}

// SetDraft keeps what the owner entered. The preview showed something else.
func (r *WaitingBooks) SetDraft(folder string, draft model.Book) error {
	data, err := json.Marshal(draft)
	if err != nil {
		return err
	}
	return r.set(folder, "draft = ?, plan = 0", string(data))
}

// SetPlan keeps the preview of a book and the folder of RootWork it needs;
// plan is 0 while that is made.
func (r *WaitingBooks) SetPlan(folder, work string, plan int64) error {
	return r.set(folder, "work = ?, plan = ?", work, plan)
}

func (r *WaitingBooks) set(folder, what string, values ...any) error {
	res, err := r.db.Exec("UPDATE waiting_books SET "+what+" WHERE folder = ?", append(values, folder)...)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNoBook
}

// Drop forgets books that left the inbox.
func (r *WaitingBooks) Drop(folders ...string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, folder := range folders {
			if _, err := tx.Exec("DELETE FROM waiting_books WHERE folder = ?", folder); err != nil {
				return err
			}
		}
		return nil
	})
}

func scanWaiting(row scanner) (model.WaitingBook, error) {
	var out model.WaitingBook
	var folder, entry, draft string
	if err := row.Scan(&folder, &out.Library, &entry, &out.Problem, &draft, &out.Work, &out.Plan); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(entry), &out.BookEntry); err != nil {
		return out, err
	}
	if draft == "" {
		return out, nil
	}
	out.Draft = &model.Book{}
	return out, json.Unmarshal([]byte(draft), out.Draft)
}
