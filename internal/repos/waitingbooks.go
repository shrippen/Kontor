package repos

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// WaitingBooks keeps the audiobooks of the inbox, of all libraries. One whose folder is
// gone is kept too, for it may come back; only Away, Gone, Put, SetPlan and Drop know of it.
type WaitingBooks struct{ db *sql.DB }

// NewWaitingBooks returns the store on d.
func NewWaitingBooks(d *sql.DB) *WaitingBooks { return &WaitingBooks{db: d} }

const waitingCols = "folder, library, entry, problem, draft, work, plan, search, offer, taken, chapters, auto, gone"

// All returns every book that waits, by its folder.
func (r *WaitingBooks) All() ([]model.WaitingBook, error) { return r.list("gone = 0") }

// Away returns those whose folder is gone, by it.
func (r *WaitingBooks) Away() ([]model.WaitingBook, error) { return r.list("gone > 0") }

// Labelled are those of All in one library that can be read and that the last round left
// with one of these labels. What their files say is missing: a page asks for many.
func (r *WaitingBooks) Labelled(library string, labels ...model.BookHeld) ([]model.WaitingBook, error) {
	wanted, _ := json.Marshal(labels) // strings
	return r.query(strings.Replace(waitingCols, "entry", "'{}'", 1), `gone = 0 AND library = ? AND problem = ''
		AND CASE auto WHEN '' THEN '' ELSE json_extract(auto, '$.Held') END IN (SELECT value FROM json_each(?))`, library, string(wanted))
}

func (r *WaitingBooks) list(which string) ([]model.WaitingBook, error) {
	return r.query(waitingCols, which)
}

func (r *WaitingBooks) query(cols, which string, args ...any) ([]model.WaitingBook, error) {
	return collect(r.db, "SELECT "+cols+" FROM waiting_books WHERE "+which+" ORDER BY folder", args, scanWaiting)
}

// Get returns the book of a folder, or ErrNoBook.
func (r *WaitingBooks) Get(folder string) (model.WaitingBook, error) {
	return listed(r.db, folder)
}

// querier is the database, or a transaction in it.
type querier interface {
	QueryRow(query string, args ...any) *sql.Row
}

// listed is getWaiting for a book whose folder is there.
func listed(from querier, folder string) (model.WaitingBook, error) {
	book, err := getWaiting(from, folder)
	if err == nil && !book.Gone.IsZero() {
		return model.WaitingBook{}, ErrNoBook
	}
	return book, err
}

func getWaiting(from querier, folder string) (model.WaitingBook, error) {
	book, err := scanWaiting(from.QueryRow("SELECT "+waitingCols+" FROM waiting_books WHERE folder = ?", folder))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoBook
	}
	return book, err
}

// Preview says what becomes of the preview of a book that is read again.
type Preview string

const (
	KeepPreview Preview = "keep" // unless more of them can be read now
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
	WHERE c.state <> '%s' AND NOT (c.state = '%[3]s' AND NOT EXISTS (SELECT 1 FROM waiting_books w WHERE w.folder = ?1 AND w.gone = 0))
		AND (c.id > ?2 OR c.id IN (SELECT value FROM json_each(?3)) OR c.state IN (SELECT value FROM json_each(?4)))
		AND ((s.from_root = '%[2]s' AND s.from_rel > ?1 || '/' AND s.from_rel < ?1 || '0')
			OR (s.to_root = '%[2]s' AND s.to_rel > ?1 || '/' AND s.to_rel < ?1 || '0'))))`, model.StatePlanned, model.RootInbox, model.StateStuck)

func openStates() string {
	out, _ := json.Marshal(model.OpenStates) // strings
	return string(out)
}

// Put stores what the files of a book say. The draft stays, the preview only if
// it is one of what they say now. done is false if a change moved some since
// the look: then nothing is stored.
//
// A book that was gone is back. Dropping the preview of one means that others of its
// files came: then all else goes too, and only whether it is the owner's stays.
func (r *WaitingBooks) Put(look Look, book model.WaitingBook, preview Preview) (done bool, err error) {
	entry, err := json.Marshal(book.BookEntry)
	if err != nil {
		return false, err
	}
	err = db.Tx(r.db, func(tx *sql.Tx) error {
		before, err := getWaiting(tx, book.Folder)
		if err != nil && !errors.Is(err, ErrNoBook) {
			return err
		}
		done, err = did(tx.Exec(`INSERT INTO waiting_books (folder, library, entry, problem) SELECT ?1, ?5, ?6, ?7 WHERE `+untouched+`
			ON CONFLICT (folder) DO UPDATE SET library = ?5, entry = ?6, problem = ?7, gone = 0,
				work = iif(?8 = 'keep', work, ''), plan = iif(?8 = 'keep', plan, 0)`,
			book.Folder, look.last, look.open, openStates(), book.Library, string(entry), book.Problem, preview))
		if err == nil && done && !before.Gone.IsZero() && preview == DropPreview {
			return write(tx, model.WaitingBook{BookEntry: book.BookEntry, Auto: owners(before)}, nil)
		}
		if err != nil || !done || before.Plan == 0 {
			return err
		}

		// Read back, as JSON may change a text: both are what the page shows.
		now, err := getWaiting(tx, book.Folder)
		if err != nil || now.SamePreview(before) {
			return err
		}
		_, err = tx.Exec("UPDATE waiting_books SET plan = 0 WHERE folder = ?", book.Folder)
		return err
	})
	return done, err
}

// owners is what stays of a book when others of its files come: whose it is, and which it
// was.
func owners(book model.WaitingBook) *model.BookAuto {
	if book.Auto == nil {
		return nil
	}
	return &model.BookAuto{Owner: book.Auto.Owner, Of: book.Auto.Of}
}

// Gone takes a book off the list whose folder a look at that time did not find. All that
// is known of it stays until Put or Drop, unless its change took it in: then it does not
// come back. done is false if a change moved it since: then it stays on the list.
func (r *WaitingBooks) Gone(look Look, folder string, at time.Time) (done bool, err error) {
	done, err = did(r.db.Exec("DELETE FROM waiting_books WHERE folder = ?1 AND plan IN (SELECT id FROM changes WHERE state = ?5) AND "+untouched,
		folder, look.last, look.open, openStates(), model.StateApplied))
	if err != nil || done {
		return done, err
	}
	return did(r.db.Exec("UPDATE waiting_books SET gone = ?5 WHERE folder = ?1 AND "+untouched, folder, look.last, look.open, openStates(), at.Unix()))
}

func did(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// Cover is a picture of a service: whole, and small for the page.
type Cover struct {
	Sum            string // of Picture
	Picture, Thumb []byte
}

// Change lets change alter what is not of the files: draft, work, plan, search,
// offer, taken, chosen and auto. Nothing else comes in between; an error leaves all as
// it was. Of the covers, new ones too, those of draft and offer are kept.
func (r *WaitingBooks) Change(folder string, change func(*model.WaitingBook) error, covers ...Cover) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		book, err := listed(tx, folder)
		if err != nil {
			return err
		}
		if err := change(&book); err != nil {
			return err
		}
		return write(tx, book, covers)
	})
}

// write stores what is not of the files, and which covers that needs.
func write(tx *sql.Tx, book model.WaitingBook, covers []Cover) error {
	draft, err := draftText(book)
	if err != nil {
		return err
	}
	texts := [6]any{draft}
	for i, part := range []any{book.Search, book.Offer, book.Taken, book.Chosen, book.Auto} {
		data, err := json.Marshal(part)
		if err != nil {
			return err
		}
		if texts[i+1] = string(data); texts[i+1] == "null" {
			texts[i+1] = ""
		}
	}
	_, err = tx.Exec("UPDATE waiting_books SET draft = ?, search = ?, offer = ?, taken = ?, chapters = ?, auto = ?, work = ?, plan = ? WHERE folder = ?",
		append(texts[:], book.Work, book.Plan, book.Folder)...)
	if err != nil {
		return err
	}
	return keepCovers(tx, book, covers)
}

func keepCovers(tx *sql.Tx, book model.WaitingBook, covers []Cover) error {
	for _, c := range covers {
		if _, err := tx.Exec("INSERT OR REPLACE INTO waiting_covers (folder, sum, picture, thumb) VALUES (?, ?, ?, ?)", book.Folder, c.Sum, c.Picture, c.Thumb); err != nil {
			return err
		}
	}
	var offered string
	if book.Offer != nil {
		offered = book.Offer.Cover
	}
	_, err := tx.Exec("DELETE FROM waiting_covers WHERE folder = ? AND sum NOT IN (?, ?)", book.Folder, book.Wanted().Cover, offered)
	return err
}

// SetPlan keeps the preview of a book and the folder of RootWork it needs;
// plan is 0 while that is made.
func (r *WaitingBooks) SetPlan(folder, work string, plan int64) error {
	done, err := did(r.db.Exec("UPDATE waiting_books SET work = ?, plan = ? WHERE folder = ?", work, plan, folder))
	if err == nil && !done {
		err = ErrNoBook
	}
	return err
}

// Cover is a picture of a service kept for a book, whole and small; empty if
// there is none with this sum.
func (r *WaitingBooks) Cover(folder, sum string) (picture, thumb []byte, err error) {
	err = r.db.QueryRow("SELECT picture, thumb FROM waiting_covers WHERE folder = ? AND sum = ?", folder, sum).Scan(&picture, &thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	return picture, thumb, err
}

// Drop forgets a book: it was taken in, or is gone for long.
func (r *WaitingBooks) Drop(folder string) error {
	_, err := r.db.Exec("DELETE FROM waiting_books WHERE folder = ?", folder)
	return err
}

// lanes are those of the inbox between which a book is moved.
var lanes = []string{model.LaneAuto, model.LanePreview}

// followLane keeps all of a book, but for its preview, with its folder when a
// change moves it to the other lane or takes that back:
//
//	auto/Audiobooks/Fog  <->  preview/Audiobooks/Fog
//
// What a look put there meanwhile gives way.
func followLane(tx *sql.Tx, change model.Change) error {
	from, to, ok := laneMove(change)
	if !ok {
		return nil
	}
	if _, err := getWaiting(tx, from); errors.Is(err, ErrNoBook) {
		return nil
	} else if err != nil {
		return err
	}
	for _, step := range []struct {
		query string
		args  []any
	}{
		{"DELETE FROM waiting_books WHERE folder = ?1", []any{to}},
		{"INSERT INTO waiting_books (" + waitingCols + `) SELECT ?2, library, entry, problem, draft, '', 0, search, offer, taken, chapters, auto, 0
			FROM waiting_books WHERE folder = ?1`, []any{from, to}},
		{"UPDATE waiting_covers SET folder = ?2 WHERE folder = ?1", []any{from, to}},
		{"DELETE FROM waiting_books WHERE folder = ?1", []any{from}},
	} {
		if _, err := tx.Exec(step.query, step.args...); err != nil {
			return err
		}
	}
	return nil
}

// laneMove are the folder of a book a change empties and the one it fills, if
// it does nothing but move files from one lane to the other.
func laneMove(change model.Change) (from, to string, ok bool) {
	for _, step := range change.Steps {
		if step.Kind != model.StepMove || step.From.Root != model.RootInbox || step.To.Root != model.RootInbox {
			return "", "", false
		}
		// "auto/Audiobooks/Fog/CD1/1.mp3": lane, library, book, file.
		was, will := strings.SplitN(step.From.Rel, "/", 4), strings.SplitN(step.To.Rel, "/", 4)
		if len(was) != 4 || len(will) != 4 || !slices.Equal(was[1:], will[1:]) || was[0] == will[0] ||
			!slices.Contains(lanes, was[0]) || !slices.Contains(lanes, will[0]) {
			return "", "", false
		}
		left, filled := strings.Join(was[:3], "/"), strings.Join(will[:3], "/")
		if from != "" && (from != left || to != filled) {
			return "", "", false
		}
		from, to = left, filled
	}
	return from, to, from != ""
}

func scanWaiting(row scanner) (model.WaitingBook, error) {
	var out model.WaitingBook
	var gone int64
	var folder, entry, draft, search, offer, taken, chapters, auto string
	if err := row.Scan(&folder, &out.Library, &entry, &out.Problem, &draft, &out.Work, &out.Plan, &search, &offer, &taken, &chapters, &auto, &gone); err != nil {
		return out, err
	}
	if err := json.Unmarshal([]byte(entry), &out.BookEntry); err != nil {
		return out, err
	}
	// JSON has no name that is not UTF-8: it holds another there.
	out.Folder = folder
	if gone > 0 {
		out.Gone = time.Unix(gone, 0)
	}
	return out, errors.Join(draftOf(draft, &out), optional(search, &out.Search), optional(offer, &out.Offer), optional(taken, &out.Taken), optional(chapters, &out.Chosen), optional(auto, &out.Auto))
}

// lateFields are the fields of model.Book that joined after drafts were first
// stored. A draft names them only where it differs from the files. Else these
// count, also what was not read yet, as after migration 0086:
//
//	files "House", draft without Publisher ─► "House"
//	files "House", draft Publisher ""      ─► emptied by the owner
var lateFields = []string{"Subtitle", "Publisher"}

// byName are the fields of a book as they are stored.
func byName(book model.Book) (map[string]json.RawMessage, error) {
	data, err := json.Marshal(book)
	if err != nil {
		return nil, err
	}
	var out map[string]json.RawMessage
	return out, json.Unmarshal(data, &out)
}

// draftText is the draft as stored, "" if there is none.
func draftText(book model.WaitingBook) (string, error) {
	if book.Draft == nil {
		return "", nil
	}
	fields, err := byName(*book.Draft)
	if err != nil {
		return "", err
	}
	files, err := byName(book.Book.Clean())
	if err != nil {
		return "", err
	}
	for _, name := range lateFields {
		if bytes.Equal(fields[name], files[name]) {
			delete(fields, name)
		}
	}
	data, err := json.Marshal(fields)
	return string(data), err
}

// draftOf reads the draft of a book.
func draftOf(text string, book *model.WaitingBook) error {
	if text == "" {
		return nil
	}
	files, err := byName(book.Book.Clean())
	if err != nil {
		return err
	}

	// What the draft names goes over what the files say.
	fields := map[string]json.RawMessage{}
	for _, name := range lateFields {
		fields[name] = files[name]
	}
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		return err
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	book.Draft = &model.Book{}
	return json.Unmarshal(data, book.Draft)
}

// optional reads a JSON column where "" is nil.
func optional[T any](text string, into **T) error {
	if text == "" {
		return nil
	}
	*into = new(T)
	return json.Unmarshal([]byte(text), *into)
}
