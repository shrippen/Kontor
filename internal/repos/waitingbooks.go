package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"kontor/internal/model"
)

// WaitingBooks keeps the audiobooks of the inbox, of all libraries.
type WaitingBooks struct{ db *sql.DB }

// NewWaitingBooks returns the store on d.
func NewWaitingBooks(d *sql.DB) *WaitingBooks { return &WaitingBooks{db: d} }

const waitingCols = "folder, library, entry, problem, draft, work, plan, search, offer, taken"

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

// Look is a moment in the record of changes, from before the inbox is listed.
// Changes move its files one by one: a list made meanwhile shows half a book.
type Look struct {
	last int64  // the newest change
	open string // JSON: the changes that were planned or not over
}

// Look returns this moment.
func (r *WaitingBooks) Look() (Look, error) {
	var out Look
	err := r.db.QueryRow("SELECT ifnull(max(id), 0), json_group_array(id) FILTER (WHERE state = ? OR state IN (SELECT value FROM json_each(?))) FROM changes",
		model.StatePlanned, openStates()).Scan(&out.last, &out.open)
	return out, err
}

// untouched is true if no change moved files of folder ?1 since a Look (its
// last ?2, its open ?3), nor may still; ?4 is openStates. Two do not count:
//
//	a change below the folder of a library itself: it moves books, not what lies there
//	a stuck one, if the book is not on the list: the owner has to see it there
var untouched = fmt.Sprintf(`(?1 NOT LIKE '%%/%%/%%' OR NOT EXISTS (
	SELECT 1 FROM changes c JOIN steps s ON s.change_id = c.id
	WHERE c.state <> '%s' AND NOT (c.state = '%[3]s' AND NOT EXISTS (SELECT 1 FROM waiting_books w WHERE w.folder = ?1))
		AND (c.id > ?2 OR c.id IN (SELECT value FROM json_each(?3)) OR c.state IN (SELECT value FROM json_each(?4)))
		AND ((s.from_root = '%[2]s' AND s.from_rel > ?1 || '/' AND s.from_rel < ?1 || '0')
			OR (s.to_root = '%[2]s' AND s.to_rel > ?1 || '/' AND s.to_rel < ?1 || '0'))))`, model.StatePlanned, model.RootInbox, model.StateStuck)

func openStates() string {
	out, _ := json.Marshal(model.OpenStates) // strings
	return string(out)
}

// Put stores what the files of a book say. The draft stays. done is false if a
// change moved some since the look: then nothing is stored.
func (r *WaitingBooks) Put(look Look, book model.WaitingBook, preview Preview) (done bool, err error) {
	entry, err := json.Marshal(book.BookEntry)
	if err != nil {
		return false, err
	}
	return did(r.db.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) SELECT ?1, ?5, ?6, ?7 WHERE `+untouched+`
		ON CONFLICT (folder) DO UPDATE SET library = ?5, entry = ?6, problem = ?7,
			work = iif(?8 = 'keep', work, ''), plan = iif(?8 = 'keep', plan, 0)`,
		book.Folder, look.last, look.open, openStates(), book.Library, string(entry), book.Problem, preview))
}

// Gone forgets a book whose folder a look did not find. done is false if a
// change moved it since: then it stays.
func (r *WaitingBooks) Gone(look Look, folder string) (done bool, err error) {
	return did(r.db.Exec("DELETE FROM waiting_books WHERE folder = ?1 AND "+untouched, folder, look.last, look.open, openStates()))
}

func did(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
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
	done, err := did(r.db.Exec("UPDATE waiting_books SET "+what+" WHERE folder = ?", append(values, folder)...))
	if err != nil || done {
		return err
	}
	return ErrNoBook
}

// SetSearch keeps what a search found; an offer from before is settled.
func (r *WaitingBooks) SetSearch(folder string, search model.BookSearch) error {
	data, err := json.Marshal(search)
	if err != nil {
		return err
	}
	return r.set(folder, "search = ?, offer = ''", string(data))
}

// SetOffer keeps what Audible says of the book the owner chose.
func (r *WaitingBooks) SetOffer(folder string, offer model.Book) error {
	data, err := json.Marshal(offer)
	if err != nil {
		return err
	}
	return r.set(folder, "offer = ?", string(data))
}

// Take keeps the draft with fields of the offer and settles that. done is
// false if the offer is not the one with this ASIN any more.
func (r *WaitingBooks) Take(folder string, draft model.Book, asin string) (done bool, err error) {
	data, err := json.Marshal(draft)
	if err != nil {
		return false, err
	}
	return did(r.db.Exec("UPDATE waiting_books SET draft = ?, plan = 0, taken = offer, offer = '' WHERE folder = ? AND json_extract(nullif(offer, ''), '$.ASIN') = ?",
		string(data), folder, asin))
}

// Drop forgets a book that was taken in.
func (r *WaitingBooks) Drop(folder string) error {
	_, err := r.db.Exec("DELETE FROM waiting_books WHERE folder = ?", folder)
	return err
}

func scanWaiting(row scanner) (model.WaitingBook, error) {
	var out model.WaitingBook
	var folder, entry, draft, search, offer, taken string
	if err := row.Scan(&folder, &out.Library, &entry, &out.Problem, &draft, &out.Work, &out.Plan, &search, &offer, &taken); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(entry), &out.BookEntry); err != nil {
		return out, err
	}
	// JSON has no name that is not UTF-8: it holds another there.
	out.Folder = folder
	return out, errors.Join(optional(draft, &out.Draft), optional(search, &out.Search), optional(offer, &out.Offer), optional(taken, &out.Taken))
}

// optional reads a JSON column where "" is nil.
func optional[T any](text string, into **T) error {
	if text == "" {
		return nil
	}
	*into = new(T)
	return json.Unmarshal([]byte(text), *into)
}
