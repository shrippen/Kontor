// Package repos holds the SQL.
package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Changes stores the plans, which are also the history. What it finds by a
// library folder, by a state or as a plan is of one library; what it says
// about an inbox folder counts the changes of all, for they share the inbox.
type Changes struct {
	db      *sql.DB
	library string
}

// NewChanges returns the store on d, for the music.
func NewChanges(d *sql.DB) *Changes { return &Changes{db: d, library: model.MusicLibrary} }

// Of returns the same store for another library.
func (r *Changes) Of(library string) *Changes { return &Changes{db: r.db, library: library} }

// Library is the one the store is for.
func (r *Changes) Library() string { return r.library }

const changeCols = "id, library, kind, title, folder, state, note, coalesce(undoes, 0), created, origin, replaces, joins, run"

// ofLibrary picks the changes that count for a folder of one library: its
// own, and every shelve or undo of one, whose folder is one of the inbox.
// Its arguments are from inLibrary.
const ofLibrary = `(library = ? OR kind = ?
	OR EXISTS (SELECT 1 FROM changes u WHERE u.id = changes.undoes AND u.kind = ?))`

func (r *Changes) inLibrary() []any {
	return []any{r.library, model.ChangeShelve, model.ChangeShelve}
}

// Add stores a planned change of this library and returns its number.
func (r *Changes) Add(change model.Change) (int64, error) {
	var id int64
	joins, err := joinsText(change.Joins)
	if err != nil {
		return 0, err
	}
	err = db.Tx(r.db, func(tx *sql.Tx) error {
		undoes := sql.NullInt64{Int64: change.Undoes, Valid: change.Undoes != 0}
		res, err := tx.Exec("INSERT INTO changes (library, kind, title, folder, state, undoes, created, origin, replaces, joins, run) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			r.library, change.Kind, change.Title, change.Folder, change.State, undoes, change.Created.Unix(), change.Origin, change.Replaces, joins, change.Run)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}

		run := newBatch(tx)
		for seq, step := range change.Steps {
			if err := addStep(run, id, seq, step); err != nil {
				return err
			}
		}
		return nil
	})
	return id, err
}

// joinsText is how Change.Joins is stored: a JSON list, "" for none.
func joinsText(joins []string) (string, error) {
	if len(joins) == 0 {
		return "", nil
	}
	text, err := json.Marshal(joins)
	return string(text), err
}

func addStep(tx execer, id int64, seq int, step model.Step) error {
	before, err := json.Marshal(step.Before)
	if err != nil {
		return err
	}
	after, err := json.Marshal(step.After)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, from_sum, before, after, images)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, seq, step.Kind, step.From.Root, step.From.Rel, step.To.Root, step.To.Rel, step.FromSum, string(before), string(after), step.Images)
	if err != nil || step.Content == "" {
		return err
	}

	// As bytes: a picture is no text.
	_, err = tx.Exec("INSERT INTO contents (change_id, seq, data) VALUES (?, ?, ?)", id, seq, []byte(step.Content))
	return err
}

// ErrNoChange means there is no change of this number.
var ErrNoChange = errors.New("no such change")

// Get returns one change of any library with its steps, to be shown: they
// lack their Content. A change to be carried out comes from Full.
func (r *Changes) Get(id int64) (model.Change, error) {
	change, err := scanChange(r.db.QueryRow("SELECT "+changeCols+" FROM changes WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return change, fmt.Errorf("%w: %d", ErrNoChange, id)
	}
	if err != nil {
		return change, err
	}
	change.Steps, err = r.steps(id)
	return change, err
}

// Full is Get with what the write steps put into their files.
func (r *Changes) Full(id int64) (model.Change, error) {
	change, err := r.Get(id)
	if err != nil {
		return change, err
	}
	rows, err := r.db.Query("SELECT seq, data FROM contents WHERE change_id = ?", id)
	if err != nil {
		return change, err
	}
	defer rows.Close()

	for rows.Next() {
		var seq int
		var data []byte
		if err := rows.Scan(&seq, &data); err != nil {
			return change, err
		}
		change.Steps[seq].Content = string(data) // seq counts the steps from 0
	}
	return change, rows.Err()
}

// List returns the newest changes of all libraries first, without their steps.
func (r *Changes) List(limit int) ([]model.Change, error) {
	return r.list("ORDER BY id DESC LIMIT ?", limit)
}

// NextRun is a number no change of this library has as its run.
func (r *Changes) NextRun() (run int64, err error) {
	err = r.db.QueryRow("SELECT coalesce(max(run), 0) + 1 FROM changes WHERE library = ?", r.library).Scan(&run)
	return run, err
}

// OfRun returns the changes of a run that stand, newest first, without their
// steps.
func (r *Changes) OfRun(run int64) ([]model.Change, error) {
	return r.list("WHERE library = ? AND run = ? AND state = ? ORDER BY id DESC", r.library, run, model.StateApplied)
}

// list returns the changes a query picks, without their steps.
func (r *Changes) list(which string, args ...any) ([]model.Change, error) {
	rows, err := r.db.Query("SELECT "+changeCols+" FROM changes "+which, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Change
	for rows.Next() {
		change, err := scanChange(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, change)
	}
	return out, rows.Err()
}

// Page returns the numbers of limit changes of all libraries after the first
// offset, newest first. Here and in OfFolder a preview is left out: it
// changed nothing.
func (r *Changes) Page(limit, offset int) ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE state <> ? ORDER BY id DESC LIMIT ? OFFSET ?", model.StatePlanned, limit, offset)
}

// OfFolder returns the numbers of the changes that write or replace a
// library folder, newest first; a shelve's folder is one of the inbox.
func (r *Changes) OfFolder(folder string) ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE library = ? AND (folder = ? OR replaces = ?) AND kind <> ? AND state <> ? ORDER BY id DESC", r.library, folder, folder, model.ChangeShelve, model.StatePlanned)
}

// Unfinished returns the numbers of the changes a crash interrupted.
func (r *Changes) Unfinished() ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE library = ? AND state IN (?, ?) ORDER BY id", r.library, model.StateRunning, model.StateReverting)
}

// Open returns the numbers of the changes of the library that are not over.
func (r *Changes) Open() ([]int64, error) {
	args := []any{r.library}
	for _, state := range model.OpenStates {
		args = append(args, state)
	}
	return r.ids("SELECT id FROM changes WHERE library = ? AND state IN (?"+
		strings.Repeat(", ?", len(model.OpenStates)-1)+") ORDER BY id", args...)
}

// Joined returns the files of the work folder that the changes of all
// libraries which are not over copy from.
func (r *Changes) Joined() ([]string, error) {
	args := []any{model.RootWork}
	for _, state := range model.OpenStates {
		args = append(args, state)
	}
	rows, err := r.db.Query("SELECT DISTINCT s.from_rel FROM steps s JOIN changes c ON c.id = s.change_id WHERE s.from_root = ? AND c.state IN (?"+
		strings.Repeat(", ?", len(model.OpenStates)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var file string
		if err := rows.Scan(&file); err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, rows.Err()
}

// ids reads the numbers a query selects.
func (r *Changes) ids(query string, args ...any) ([]int64, error) {
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// FolderBusy returns a change of the folder, as the folder it touches or
// the one it replaces, that has not come to an end, or 0. A stuck one
// counts: its retry must not meet files of a later change.
func (r *Changes) FolderBusy(folder string) (id int64, state model.ChangeState, err error) {
	return r.open("folder = ? OR replaces = ?", folder, folder)
}

// BelowBusy is FolderBusy for all that lies below a folder: "Ann/Fog/x" for
// "Ann/Fog". The names from "Ann/Fog/" on end before "Ann/Fog0", as "0" is the
// sign after "/".
func (r *Changes) BelowBusy(folder string) (id int64, state model.ChangeState, err error) {
	first, end := folder+"/", folder+"0"
	return r.open("folder >= ? AND folder < ? OR replaces >= ? AND replaces < ?", first, end, first, end)
}

// open returns the first change of the library, of those where is true for,
// that has not come to an end, or 0.
func (r *Changes) open(where string, of ...any) (id int64, state model.ChangeState, err error) {
	args := append(r.inLibrary(), of...)
	for _, state := range model.OpenStates {
		args = append(args, state)
	}
	err = r.db.QueryRow("SELECT id, state FROM changes WHERE "+ofLibrary+" AND ("+where+") AND state IN (?"+
		strings.Repeat(", ?", len(model.OpenStates)-1)+") ORDER BY id LIMIT 1", args...).Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, state, err
}

// MovedTo returns the folder a book is in now that a change of this library
// put into another: moves that stand took it on.
//
//	change 3 into Ann/x, 7: Ann/x ─► Ann/y, 9: Ann/y ─► Ann/Fog
func (r *Changes) MovedTo(id int64, folder string) (string, error) {
	for {
		var next string
		err := r.db.QueryRow("SELECT id, folder FROM changes WHERE library = ? AND kind = ? AND state = ? AND replaces = ? AND id > ? ORDER BY id LIMIT 1",
			r.library, model.ChangeMove, model.StateApplied, folder, id).Scan(&id, &next)
		if errors.Is(err, sql.ErrNoRows) {
			return folder, nil
		}
		if err != nil {
			return "", err
		}
		folder = next
	}
}

// PlannedEdit returns the newest preview of an edit of a library folder, or
// 0 when there is none or the folder was changed since.
func (r *Changes) PlannedEdit(folder string) (int64, error) {
	var id int64
	err := r.db.QueryRow(`SELECT coalesce(max(id), 0) FROM changes WHERE library = ? AND folder = ? AND kind = ? AND state = ?
		AND id > (SELECT coalesce(max(id), 0) FROM changes WHERE library = ? AND (folder = ? OR replaces = ?) AND state <> ?)`,
		r.library, folder, model.ChangeEdit, model.StatePlanned, r.library, folder, folder, model.StatePlanned).Scan(&id)
	return id, err
}

// Later returns a change that wrote the same folder after this one and still
// stands, or 0. A change that replaces a folder writes it, and one that
// replaced the folder this one wrote or replaced counts too. So does an
// import of what was put into the inbox folder a shelve emptied, or stayed
// there: what came back would count as imported. For the move of a book see onward.
func (r *Changes) Later(change model.Change) (int64, error) {
	if change.Kind == model.ChangeMove {
		return r.onward(change)
	}
	var id int64
	args := append(r.inLibrary(), change.ID, model.ChangeUndo, model.StateApplied, change.Folder, change.Replaces, change.Folder, change.Replaces)
	err := r.db.QueryRow(`SELECT id FROM changes WHERE `+ofLibrary+` AND id > ? AND kind <> ? AND state = ?
		AND (folder IN (?, ?) OR (replaces <> '' AND replaces IN (?, ?))) ORDER BY id LIMIT 1`, args...).Scan(&id)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	if change.Kind != model.ChangeShelve {
		return 0, nil
	}

	id, state, err := r.Tried(change.Folder)
	if err != nil || id < change.ID || state == model.StateUndone || state == model.StateFailed {
		return 0, err
	}
	return id, nil
}

// onward returns the change that wrote or moved the very book after a move put it
// into its folder, and still stands, or 0. The first one there tells whose they are:
//
//	1: Ann/x ─► Ann/Fog, 2: Ann/Fog ─► Ann/Sea      2 is of the same book
//	1: Ann/x ─► Ann/Fog, 2: Ann/y ─► Ann/Fog        the book was gone: 2 is of another
//
// A book that came to the old place is no reason either: it may be gone again, and
// else its files are in the way.
func (r *Changes) onward(move model.Change) (int64, error) {
	var id int64
	var kind model.ChangeKind
	var from string
	err := r.db.QueryRow(`SELECT id, kind, replaces FROM changes WHERE library = ? AND id > ? AND kind NOT IN (?, ?) AND state = ?
		AND (folder = ? OR replaces = ?) ORDER BY id LIMIT 1`,
		r.library, move.ID, model.ChangeUndo, model.ChangeShelve, model.StateApplied, move.Folder, move.Folder).Scan(&id, &kind, &from)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if came := kind == model.ChangeMove || kind == model.ChangeImport; came && from != move.Folder {
		return 0, err
	}
	return id, err
}

// Newer returns the newest change after one of these moves that put a book into the
// folder the move left, one around it or one in it, or took one from there, and still
// stands, or 0. If a move goes back before that one, one book may be in the way of the
// other, or lie in it:
//
//	1: Ann/Box/[P] ─► Ann/P, 2: Ann/x ─► Ann/Box        2 had better go back first
//
// The moves themselves do not count: they go back together, the newest first.
func (r *Changes) Newer(moves []model.Change) (int64, error) {
	left, above, own := map[string]int64{}, map[string]int64{}, map[int64]bool{} // folder → oldest move
	oldest := int64(math.MaxInt64)
	note := func(in map[string]int64, folder string, id int64) {
		if known, ok := in[folder]; !ok || id < known {
			in[folder] = id
		}
	}
	for _, move := range moves {
		own[move.ID] = true
		if move.Kind != model.ChangeMove {
			continue
		}
		oldest = min(oldest, move.ID)
		note(left, move.Replaces, move.ID)
		for up := path.Dir(move.Replaces); up != "."; up = path.Dir(up) {
			note(above, up, move.ID)
		}
	}
	if len(left) == 0 {
		return 0, nil
	}

	near := func(folder string, id int64) bool {
		if first, ok := above[folder]; ok && first < id {
			return true
		}
		for up := folder; up != "."; up = path.Dir(up) {
			if first, ok := left[up]; ok && first < id {
				return true
			}
		}
		return false
	}
	return r.newest(oldest, func(id int64, folder, replaces string) bool {
		return !own[id] && (near(folder, id) || replaces != "" && near(replaces, id))
	})
}

// newest returns the newest move or import after a change that stands and is asked
// for, or 0.
func (r *Changes) newest(after int64, asked func(id int64, folder, replaces string) bool) (int64, error) {
	rows, err := r.db.Query("SELECT id, folder, replaces FROM changes WHERE library = ? AND id > ? AND kind IN (?, ?) AND state = ? ORDER BY id DESC",
		r.library, after, model.ChangeMove, model.ChangeImport, model.StateApplied)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var folder, replaces string
		if err := rows.Scan(&id, &folder, &replaces); err != nil {
			return 0, err
		}
		if asked(id, folder, replaces) {
			return id, nil
		}
	}
	return 0, rows.Err()
}

// SetState moves a change on; note says why it failed.
func (r *Changes) SetState(id int64, state model.ChangeState, note string) error {
	_, err := r.db.Exec("UPDATE changes SET state = ?, note = ? WHERE id = ?", state, note, id)
	return err
}

// MarkDone logs that a step is on disk, and the hash of what it wrote.
func (r *Changes) MarkDone(id int64, seq int, sum string) error {
	_, err := r.db.Exec("UPDATE steps SET to_sum = ? WHERE change_id = ? AND seq = ?", sum, id, seq)
	return err
}

// Finish marks a change applied and brings the catalogue up to date, in one
// transaction. Without an entry the folder is gone. A change that replaces
// another folder than the one it writes (change.Replaces) also takes
// replaced, the entry of that folder now, in the same way.
func (r *Changes) Finish(change model.Change, entry, replaced *model.Entry, now time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := end(tx, change); err != nil {
			return err
		}
		if err := keep(tx, change.Folder, entry); err != nil {
			return err
		}
		if err := came(tx, change, now); err != nil {
			return err
		}
		if change.Replaces == "" || change.Replaces == change.Folder {
			return nil
		}
		return keep(tx, change.Replaces, replaced)
	})
}

// came notes when the album of an import came in: now, or what is known of
// the one it replaces. That one's note stays, so undo finds it as it was. An
// album that only gets lacking tracks keeps its day.
func came(tx *sql.Tx, change model.Change, now time.Time) error {
	if change.Kind != model.ChangeImport || len(change.Joins) > 0 || change.Replaces == change.Folder {
		return nil
	}
	if change.Replaces != "" {
		_, err := tx.Exec(`INSERT OR REPLACE INTO album_notes (folder, added, source)
			SELECT ?, added, source FROM album_notes WHERE folder = ?`, change.Folder, change.Replaces)
		return err
	}
	_, err := tx.Exec("INSERT OR REPLACE INTO album_notes (folder, added, source) VALUES (?, ?, '')", change.Folder, now.Unix())
	return err
}

// keep puts the entry of a folder into the catalogue, or drops the folder
// if it has none.
func keep(tx *sql.Tx, folder string, entry *model.Entry) error {
	if entry == nil {
		return dropAlbum(tx, folder)
	}
	return putAlbum(tx, *entry)
}

// End marks a change applied that left the library alone: no entry of the
// catalogue changes.
func (r *Changes) End(change model.Change) error {
	return db.Tx(r.db, func(tx *sql.Tx) error { return end(tx, change) })
}

func end(tx *sql.Tx, change model.Change) error {
	if _, err := tx.Exec("UPDATE changes SET state = ?, note = '' WHERE id = ?", model.StateApplied, change.ID); err != nil {
		return err
	}
	if change.Undoes == 0 {
		return nil
	}
	_, err := tx.Exec("UPDATE changes SET state = ? WHERE id = ?", model.StateUndone, change.Undoes)
	return err
}

func (r *Changes) steps(id int64) ([]model.Step, error) {
	rows, err := r.db.Query(`SELECT kind, from_root, from_rel, to_root, to_rel, from_sum, to_sum, before, after, images
		FROM steps WHERE change_id = ? ORDER BY seq`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Step
	for rows.Next() {
		var step model.Step
		var before, after string
		if err := rows.Scan(&step.Kind, &step.From.Root, &step.From.Rel, &step.To.Root, &step.To.Rel,
			&step.FromSum, &step.ToSum, &before, &after, &step.Images); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(before), &step.Before); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(after), &step.After); err != nil {
			return nil, err
		}
		out = append(out, step)
	}
	return out, rows.Err()
}

type scanner interface{ Scan(dest ...any) error }

func scanChange(row scanner) (model.Change, error) {
	var change model.Change
	var created int64
	var joins string
	err := row.Scan(&change.ID, &change.Library, &change.Kind, &change.Title, &change.Folder, &change.State, &change.Note, &change.Undoes, &created, &change.Origin, &change.Replaces, &joins, &change.Run)
	change.Created = time.Unix(created, 0)
	if err != nil || joins == "" {
		return change, err
	}
	return change, json.Unmarshal([]byte(joins), &change.Joins)
}
