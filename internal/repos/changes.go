// Package repos holds the SQL.
package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Changes stores the plans, which are also the history.
type Changes struct{ db *sql.DB }

// NewChanges returns the store on d.
func NewChanges(d *sql.DB) *Changes { return &Changes{db: d} }

const changeCols = "id, kind, title, folder, state, note, coalesce(undoes, 0), created, origin, replaces, joins"

// Add stores a planned change and returns its number.
func (r *Changes) Add(change model.Change) (int64, error) {
	var id int64
	joins, err := joinsText(change.Joins)
	if err != nil {
		return 0, err
	}
	err = db.Tx(r.db, func(tx *sql.Tx) error {
		undoes := sql.NullInt64{Int64: change.Undoes, Valid: change.Undoes != 0}
		res, err := tx.Exec("INSERT INTO changes (kind, title, folder, state, undoes, created, origin, replaces, joins) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			change.Kind, change.Title, change.Folder, change.State, undoes, change.Created.Unix(), change.Origin, change.Replaces, joins)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}

		for seq, step := range change.Steps {
			if err := addStep(tx, id, seq, step); err != nil {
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

func addStep(tx *sql.Tx, id int64, seq int, step model.Step) error {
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

// Get returns one change with its steps, to be shown: they lack their
// Content. A change to be carried out comes from Full.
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

// List returns the newest changes first, without their steps.
func (r *Changes) List(limit int) ([]model.Change, error) {
	rows, err := r.db.Query("SELECT "+changeCols+" FROM changes ORDER BY id DESC LIMIT ?", limit)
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

// Page returns the numbers of limit changes after the first offset, newest
// first. Here and in OfFolder a preview is left out: it changed nothing.
func (r *Changes) Page(limit, offset int) ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE state <> ? ORDER BY id DESC LIMIT ? OFFSET ?", model.StatePlanned, limit, offset)
}

// OfFolder returns the numbers of the changes that write or replace a
// library folder, newest first; a shelve's folder is one of the inbox.
func (r *Changes) OfFolder(folder string) ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE (folder = ? OR replaces = ?) AND kind <> ? AND state <> ? ORDER BY id DESC", folder, folder, model.ChangeShelve, model.StatePlanned)
}

// Unfinished returns the numbers of the changes a crash interrupted.
func (r *Changes) Unfinished() ([]int64, error) {
	return r.ids("SELECT id FROM changes WHERE state IN (?, ?) ORDER BY id", model.StateRunning, model.StateReverting)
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
	err = r.db.QueryRow("SELECT id, state FROM changes WHERE (folder = ? OR replaces = ?) AND state IN (?, ?, ?) ORDER BY id LIMIT 1",
		folder, folder, model.StateRunning, model.StateReverting, model.StateStuck).Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, state, err
}

// Later returns a change that wrote the same folder after this one and still
// stands, or 0. A change that replaces a folder writes it, and one that
// replaced the folder this one wrote or replaced counts too. So does an
// import of what was put into the inbox folder a shelve emptied, or stayed
// there: what came back would count as imported.
func (r *Changes) Later(change model.Change) (int64, error) {
	var id int64
	err := r.db.QueryRow(`SELECT id FROM changes WHERE id > ? AND kind <> ? AND state = ?
		AND (folder IN (?, ?) OR (replaces <> '' AND replaces IN (?, ?))) ORDER BY id LIMIT 1`,
		change.ID, model.ChangeUndo, model.StateApplied, change.Folder, change.Replaces, change.Folder, change.Replaces).Scan(&id)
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
func (r *Changes) Finish(change model.Change, entry, replaced *model.Entry) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := end(tx, change); err != nil {
			return err
		}
		if err := keep(tx, change.Folder, entry); err != nil {
			return err
		}
		if change.Replaces == "" || change.Replaces == change.Folder {
			return nil
		}
		return keep(tx, change.Replaces, replaced)
	})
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
	err := row.Scan(&change.ID, &change.Kind, &change.Title, &change.Folder, &change.State, &change.Note, &change.Undoes, &created, &change.Origin, &change.Replaces, &joins)
	change.Created = time.Unix(created, 0)
	if err != nil || joins == "" {
		return change, err
	}
	return change, json.Unmarshal([]byte(joins), &change.Joins)
}

// Tried returns the latest import from an inbox folder that was carried
// out or began to be, and its state, or 0: one that only stayed planned
// does not count. An undone one does, so the owner's undo stands. One whose
// files left the inbox does not: what lies there now is another album.
func (r *Changes) Tried(folder string) (id int64, state model.ChangeState, err error) {
	args := []any{model.ChangeImport, model.StateRunning, model.StateReverting, model.StateApplied, model.StateUndone, model.StateFailed, model.StateStuck,
		model.RootInbox, folder, folder,
		model.RootInbox, folder, folder}
	err = r.db.QueryRow(`SELECT c.id, c.state FROM changes c
		WHERE c.kind = ? AND c.state IN (?, ?, ?, ?, ?, ?)
		AND `+fmt.Sprintf(fromFolder, "?")+`
		AND `+fmt.Sprintf(notGone, "?")+`
		ORDER BY c.id DESC LIMIT 1`, append(args, goneArgs()...)...).Scan(&id, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", nil
	}
	return id, state, err
}

// inFolder holds when step s takes a file from an inbox folder; it needs
// the root, then the folder twice, as the SQL expression given for %[1]s
// ("?" binds it). "0" follows "/", so the index steps_from answers it:
//
//	"a/One/" < "a/One/01.flac" < "a/One0"
const inFolder = "s.from_root = ? AND s.from_rel > %[1]s || '/' AND s.from_rel < %[1]s || '0'"

// fromFolder holds when a step of change c takes a file from an inbox
// folder; it needs what inFolder needs.
const fromFolder = "c.id IN (SELECT s.change_id FROM steps s WHERE " + inFolder + ")"

// leaving holds when step %[1]s of change sh took its file out of the inbox
// for change c: by a shelve, or into the trash by c or a later import (they
// clear the inbox). It counts once sh is applied, a later shelve also while
// unfinished; not if a file of c came back to its place after it (returned).
// Its values are goneArgs.
const leaving = `sh.kind IN (?, ?) AND (sh.kind = ? OR %[1]s.to_root = ?) AND sh.id >= c.id
		AND (sh.state = ? OR (sh.kind = ? AND sh.id > c.id AND sh.state IN (?, ?, ?)))
		AND NOT ` + returned

// returned holds when an undo after change sh put a file change c took from
// the inbox back to its place there. The hash tells it from the file of
// another album in a folder of the same name. Moving the folder back there
// by hand does not count: that asks for a new import.
//
//	1 import x (undone)  2 trash x  3 import another x  4 undo of 2: x counts
const returned = `EXISTS (SELECT 1 FROM changes b JOIN steps bs ON bs.change_id = b.id
			JOIN steps cs ON cs.change_id = c.id AND cs.from_root = bs.to_root AND cs.from_rel = bs.to_rel AND cs.from_sum = bs.from_sum
			WHERE b.id > sh.id AND b.kind = ? AND b.state = ? AND bs.to_root = ?)`

func goneArgs() []any {
	return []any{model.ChangeShelve, model.ChangeImport, model.ChangeShelve, model.RootTrash,
		model.StateApplied, model.ChangeShelve, model.StateRunning, model.StateReverting, model.StateStuck,
		model.ChangeUndo, model.StateApplied, model.RootInbox}
}

// notGone holds when no file change c took from its folder, or lying there
// then, left it since (leaving): what is there now is another album. It
// needs what inFolder needs, then goneArgs.
var notGone = `NOT EXISTS (SELECT 1 FROM steps s JOIN changes sh ON sh.id = s.change_id
		WHERE ` + inFolder + `
		AND ` + fmt.Sprintf(leaving, "s") + `)`

// TriedStates is the state Tried gives, for many folders in one query; a
// folder with no such import is missing.
func (r *Changes) TriedStates(folders []string) (map[string]model.ChangeState, error) {
	names, err := json.Marshal(folders)
	if err != nil {
		return nil, err
	}
	const folder = "f.value"
	args := []any{string(names),
		model.ChangeImport, model.StateRunning, model.StateReverting, model.StateApplied, model.StateUndone, model.StateFailed, model.StateStuck,
		model.RootInbox, model.RootInbox}
	rows, err := r.db.Query(`SELECT f.value, t.state FROM json_each(?) f JOIN changes t ON t.id = (SELECT max(c.id) FROM changes c
		WHERE c.kind = ? AND c.state IN (?, ?, ?, ?, ?, ?)
		AND `+fmt.Sprintf(fromFolder, folder)+`
		AND `+fmt.Sprintf(notGone, folder)+`)`, append(args, goneArgs()...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.ChangeState{}
	for rows.Next() {
		var folder string
		var state model.ChangeState
		if err := rows.Scan(&folder, &state); err != nil {
			return nil, err
		}
		out[folder] = state
	}
	return out, rows.Err()
}

// Planned returns the newest import of the owner from an inbox folder that
// is only planned, or 0. What the automatic import left planned does not
// count, nor does a preview from before the folder's files left.
func (r *Changes) Planned(folder string) (int64, error) {
	var id int64
	args := []any{model.ChangeImport, model.StatePlanned, model.OriginOwner,
		model.RootInbox, folder, folder,
		model.RootInbox, folder, folder}
	err := r.db.QueryRow("SELECT c.id FROM changes c WHERE c.kind = ? AND c.state = ? AND c.origin = ? AND "+fmt.Sprintf(fromFolder, "?")+" AND "+fmt.Sprintf(notGone, "?")+" ORDER BY c.id DESC LIMIT 1", append(args, goneArgs()...)...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// Imported returns the library folders of the other imports that took a
// file of this import from the inbox and still stand or may. Undone and
// failed ones do not count: their files are back; nor does one whose file
// a later shelve took from there, or an earlier one that cleared the inbox:
// this import was planned after it, so its file is a new one. A preview
// older than the other import is still refused.
func (r *Changes) Imported(change model.Change) ([]string, error) {
	args := []any{change.ID, model.ChangeImport, model.StateRunning, model.StateReverting, model.StateApplied, model.StateStuck,
		model.RootInbox, change.ID, model.RootInbox}
	rows, err := r.db.Query(`SELECT DISTINCT c.folder FROM changes c JOIN steps s ON s.change_id = c.id
		WHERE c.id <> ? AND c.kind = ? AND c.state IN (?, ?, ?, ?) AND s.from_root = ?
		AND s.from_rel IN (SELECT from_rel FROM steps WHERE change_id = ? AND from_root = ?)
		AND NOT EXISTS (SELECT 1 FROM changes sh JOIN steps ss ON ss.change_id = sh.id
			WHERE `+fmt.Sprintf(leaving, "ss")+`
			AND (sh.kind = ? OR c.id < ?)
			AND ss.from_root = s.from_root AND ss.from_rel = s.from_rel)
		ORDER BY c.folder`, append(append(args, goneArgs()...), model.ChangeShelve, change.ID)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out = append(out, folder)
	}
	return out, rows.Err()
}
