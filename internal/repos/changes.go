// Package repos holds the SQL.
package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"path"
	"slices"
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

const changeCols = "id, library, kind, title, folder, state, note, coalesce(undoes, 0), created, origin, replaces, joins, run, spared, doubts"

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
	spared, err := sparedText(change)
	if err != nil {
		return 0, err
	}
	doubts, err := doubtsText(change.Doubts)
	if err != nil {
		return 0, err
	}
	report, err := reportText(change.Report)
	if err != nil {
		return 0, err
	}
	err = db.Tx(r.db, func(tx *sql.Tx) error {
		undoes := sql.NullInt64{Int64: change.Undoes, Valid: change.Undoes != 0}
		res, err := tx.Exec("INSERT INTO changes (library, kind, title, folder, state, undoes, created, origin, replaces, joins, run, spared, doubts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			r.library, change.Kind, change.Title, change.Folder, change.State, undoes, change.Created.Unix(), change.Origin, change.Replaces, joins, change.Run, spared, doubts)
		if err != nil {
			return err
		}
		if id, err = res.LastInsertId(); err != nil {
			return err
		}

		if report != "" {
			if _, err := tx.Exec("INSERT INTO reports (change_id, report) VALUES (?, ?)", id, report); err != nil {
				return err
			}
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
var ErrNoChange = model.NotFound("no such change")

// Get returns one change of any library with its steps, to be shown: they
// lack their Content. A change to be carried out comes from Full.
func (r *Changes) Get(id int64) (model.Change, error) {
	change, err := r.Head(id)
	if err != nil {
		return change, err
	}
	change.Steps, err = r.steps(id)
	return change, err
}

// Head is Get without the steps.
func (r *Changes) Head(id int64) (model.Change, error) {
	change, err := scanChange(r.db.QueryRow("SELECT "+changeCols+" FROM changes WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return change, fmt.Errorf("%w: %d", ErrNoChange, id)
	}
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

// NextRun is a number no change of this library has as its run, and no move
// that is kept, which is of the music.
func (r *Changes) NextRun() (run int64, err error) {
	err = r.db.QueryRow(`SELECT 1 + max(coalesce((SELECT max(run) FROM changes WHERE library = ?1), 0),
		coalesce((SELECT max(run) FROM moves WHERE ?1 = ''), 0))`, r.library).Scan(&run)
	return run, err
}

// OfRun returns the changes of a run that stand, newest first, without their
// steps.
func (r *Changes) OfRun(run int64) ([]model.Change, error) {
	return r.list("WHERE library = ? AND run = ? AND state = ? ORDER BY id DESC", r.library, run, model.StateApplied)
}

// DoneOfRun is OfRun with those taken back since: all a run has done.
func (r *Changes) DoneOfRun(run int64) ([]model.Change, error) {
	return r.list("WHERE library = ? AND run = ? AND state IN (?, ?) ORDER BY id DESC", r.library, run, model.StateApplied, model.StateUndone)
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

// OfFolder returns the numbers of the changes that write or replace a
// library folder, newest first; a shelve's folder is one of the inbox. A
// preview is left out: it changed nothing. An album a move brought there
// keeps the changes made where it was before.
func (r *Changes) OfFolder(folder string) ([]int64, error) {
	found, seen := map[int64]bool{}, map[string]bool{}
	if err := r.ofFolder(folder, math.MaxInt64, found, seen); err != nil {
		return nil, err
	}
	out := slices.Sorted(maps.Keys(found))
	slices.Reverse(out)
	return out, nil
}

// ofFolder adds the changes of a folder made up to the change until, then
// follows the moves that brought albums there:
//
//	move 7: A ─► B: B has 7 and, below 7, what A has
func (r *Changes) ofFolder(folder string, until int64, found map[int64]bool, seen map[string]bool) error {
	if seen[folder] {
		return nil
	}
	seen[folder] = true

	ids, err := r.ids("SELECT id FROM changes WHERE library = ? AND (folder = ? OR replaces = ?) AND kind <> ? AND state <> ? AND id <= ?", r.library, folder, folder, model.ChangeShelve, model.StatePlanned, until)
	if err != nil {
		return err
	}
	for _, id := range ids {
		found[id] = true
	}

	from, err := r.cameFrom(folder, until)
	for _, one := range from {
		found[one.change] = true
		if err := r.ofFolder(one.folder, one.change-1, found, seen); err != nil {
			return err
		}
	}
	return err
}

// origin is where a move took the files of a folder from.
type origin struct {
	change int64
	ended  int64 // when the move did
	folder string
}

func (r *Changes) cameFrom(folder string, until int64) ([]origin, error) {
	// The names from "A/" on end before "A0", see BelowBusy.
	rows, err := r.db.Query(`SELECT DISTINCT c.id, c.ended, s.from_rel, s.to_rel FROM steps s JOIN changes c ON c.id = s.change_id
		WHERE s.to_root = ? AND s.to_rel >= ? AND s.to_rel < ? AND s.from_root = ? AND c.library = ? AND c.kind = ? AND c.state = ? AND c.id <= ?`,
		model.RootLibrary, folder+"/", folder+"0", model.RootLibrary, r.library, model.ChangeMove, model.StateApplied, until)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	seen := map[origin]bool{}
	for rows.Next() {
		var id, ended int64
		var from, to string
		if err := rows.Scan(&id, &ended, &from, &to); err != nil {
			return nil, err
		}
		if path.Dir(to) == folder && path.Dir(from) != folder {
			seen[origin{change: id, ended: ended, folder: path.Dir(from)}] = true
		}
	}
	return slices.Collect(maps.Keys(seen)), rows.Err()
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

// NotOver counts the changes of all libraries that left files half done: stuck, going
// back, which one stays in while the disk fails, or interrupted. One that runs is not
// counted, see NoteCut.
func (r *Changes) NotOver() (out model.NotOver, err error) {
	err = r.db.QueryRow("SELECT count(*), coalesce(min(id), 0) FROM changes WHERE state IN (?, ?) OR state = ? AND note = ?",
		model.StateReverting, model.StateStuck, model.StateRunning, cutNote).Scan(&out.Count, &out.Oldest)
	return out, err
}

// Failed counts, by library, the albums and books whose newest change failed: it went
// back and they are as before. An import is told in the inbox. Newest is the last one
// planned: when a change was carried out is not stored.
//
//	move Ann/x ─► Ann/Fog  failed: about what is in Ann/x, else about both folders
func (r *Changes) Failed() (map[string]model.NotOver, error) {
	// Beside max a bare column is that of the same row.
	rows, err := r.db.Query(`WITH done AS (SELECT id, library, state, folder, replaces, state = ?1 AS off, kind = ?2 AS moves
				FROM changes WHERE state <> ?3 AND NOT (state = ?1 AND kind IN (?4, ?5))),
			about AS (SELECT id, library, state, folder AS at FROM done WHERE NOT (off AND moves)
				UNION ALL SELECT id, library, state, replaces FROM done WHERE replaces <> '' AND (moves OR NOT off)),
			newest AS (SELECT library, at, state, max(id) AS id FROM about
				WHERE (library, at) IN (SELECT library, at FROM about WHERE state = ?1) GROUP BY library, at)
		SELECT library, count(*), min(id) FROM newest WHERE state = ?1
			AND (library, at) IN (SELECT ?6, folder FROM albums UNION ALL SELECT library, folder FROM books) GROUP BY library`,
		model.StateFailed, model.ChangeMove, model.StatePlanned, model.ChangeImport, model.ChangeShelve, model.MusicLibrary)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.NotOver{}
	for rows.Next() {
		var library string
		var found model.NotOver
		if err := rows.Scan(&library, &found.Count, &found.Oldest); err != nil {
			return nil, err
		}
		out[library] = found
	}
	return out, rows.Err()
}

// cutNote is the note of a running change that was interrupted.
const cutNote = "interrupted"

// Uncut says whether a change of any library is running and not noted as interrupted.
func (r *Changes) Uncut() (is bool, err error) {
	err = r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM changes WHERE state = ? AND note <> ?)", model.StateRunning, cutNote).Scan(&is)
	return is, err
}

// NoteCut notes that the running changes of all libraries were interrupted, unless idle
// fails. That is asked while the database takes no other write: a writer that begins then
// takes the lock first and writes after.
func (r *Changes) NoteCut(idle func() error) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE changes SET note = ? WHERE state = ?", cutNote, model.StateRunning); err != nil {
			return err
		}
		return idle()
	})
}

// Resume takes the note of NoteCut from the changes of this library.
func (r *Changes) Resume() error {
	_, err := r.db.Exec("UPDATE changes SET note = '' WHERE state = ? AND note = ? AND library = ?", model.StateRunning, cutNote, r.library)
	return err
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
	return r.planned(model.ChangeEdit, folder)
}

// PlannedPictures is PlannedEdit for new pictures.
func (r *Changes) PlannedPictures(folder string) (int64, error) {
	return r.planned(model.ChangePicture, folder)
}

// PlannedRename is PlannedEdit for a move, which the names of files can be.
func (r *Changes) PlannedRename(folder string) (int64, error) {
	return r.planned(model.ChangeMove, folder)
}

func (r *Changes) planned(kind model.ChangeKind, folder string) (int64, error) {
	var id int64
	err := r.db.QueryRow(`SELECT coalesce(max(id), 0) FROM changes WHERE library = ? AND folder = ? AND kind = ? AND state = ?
		AND id > (SELECT coalesce(max(id), 0) FROM changes WHERE library = ? AND (folder = ? OR replaces = ?) AND state <> ?)`,
		r.library, folder, kind, model.StatePlanned, r.library, folder, folder, model.StatePlanned).Scan(&id)
	return id, err
}

// LastText returns the newest change of texts of a folder that stands, or 0.
func (r *Changes) LastText(folder string) (id int64, err error) {
	err = r.db.QueryRow("SELECT coalesce(max(id), 0) FROM changes WHERE library = ? AND folder = ? AND kind = ? AND state = ?",
		r.library, folder, model.ChangeText, model.StateApplied).Scan(&id)
	return id, err
}

// Later returns a change that wrote the same folder after this one and still
// stands, or 0. A change that replaces a folder writes it, and one that
// replaced the folder this one wrote or replaced counts too. So does an
// import of what was put into the inbox folder a shelve emptied, or stayed
// there: what came back would count as imported.
func (r *Changes) Later(change model.Change) (int64, error) {
	var id int64
	args := append(r.inLibrary(), change.ID, model.ChangeUndo, model.StateApplied, change.Folder, change.Replaces, change.Folder, change.Replaces)
	err := r.db.QueryRow(`SELECT id FROM changes WHERE `+ofLibrary+` AND id > ? AND kind <> ? AND state = ?
		AND (folder IN (?, ?) OR (replaces <> '' AND replaces IN (?, ?))) ORDER BY id LIMIT 1`, args...).Scan(&id)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	return r.LaterTaken(change)
}

// LaterTaken is the part of Later about the inbox folder a shelve emptied.
func (r *Changes) LaterTaken(change model.Change) (int64, error) {
	if change.Kind != model.ChangeShelve {
		return 0, nil
	}

	id, state, err := r.Tried(change.Folder)
	if err != nil || id < change.ID || state == model.StateUndone || state == model.StateFailed {
		return 0, err
	}
	return id, nil
}

// Took returns the newest change after one that took all these files of the library, name →
// sum, from where that one left them, and still stands, or 0. Only a move takes a file: a
// step that writes a text names its place and sum too.
func (r *Changes) Took(after int64, files map[string]string) (int64, error) {
	if len(files) == 0 {
		return 0, nil
	}
	args := []any{r.library, after, model.ChangeUndo, model.StateApplied, model.StepMove, model.RootLibrary}
	for name, sum := range files {
		args = append(args, name, sum)
	}
	args = append(args, len(files))

	var id int64
	err := r.db.QueryRow(`SELECT c.id FROM changes c JOIN steps s ON s.change_id = c.id
		WHERE c.library = ? AND c.id > ? AND c.kind <> ? AND c.state = ? AND s.kind = ? AND s.from_root = ?
		AND (s.from_rel, s.from_sum) IN (VALUES (?, ?)`+strings.Repeat(", (?, ?)", len(files)-1)+`)
		GROUP BY c.id HAVING count(DISTINCT s.from_rel) = ? ORDER BY c.id DESC LIMIT 1`, args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// Newer returns the newest change that had better go back before these moves and texts,
// and still stands, or 0. It came after one of them and
//
//   - put a book into the folder the move left, one around it or one in it, or took one
//     from there: else one may be in the way of the other, or lie in it;
//   - or changed the folder the book is in since: it may have taken it on.
//
// Of an import only the preview has a time, and it may have been done after the move: any
// near counts, but those whose book a move that stands took on. The changes themselves do
// not: they go back together, the newest first.
func (r *Changes) Newer(changes []model.Change) (int64, error) {
	near := newNear(changes)
	if near.oldest == math.MaxInt64 {
		return 0, nil // no move or text: nothing holds
	}

	rows, err := r.db.Query("SELECT id, kind, folder, replaces FROM changes WHERE library = ? AND (id > ? OR kind = ?) AND kind IN (?, ?, ?) AND state = ? ORDER BY id DESC",
		r.library, near.oldest, model.ChangeImport, model.ChangeMove, model.ChangeImport, model.ChangeText, model.StateApplied)
	if err != nil {
		return 0, err
	}
	var found []model.Change
	for rows.Next() {
		var one model.Change
		if err := rows.Scan(&one.ID, &one.Kind, &one.Folder, &one.Replaces); err != nil {
			return 0, errors.Join(err, rows.Close())
		}
		if near.has(one) {
			found = append(found, one)
		}
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, err
	}

	for _, one := range found {
		if one.Kind != model.ChangeImport {
			return one.ID, nil
		}
		if on, err := r.movedOn(one.ID); err != nil || !on {
			return one.ID, err
		}
	}
	return 0, nil
}

// movedOn says whether a later move that stands took on the book an import brought.
// From the steps of this import to those that took from the same places, not through
// all steps of the library: CROSS JOIN keeps the order, + keeps a.to_root off its index.
func (r *Changes) movedOn(imported int64) (on bool, err error) {
	err = r.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM steps a
		CROSS JOIN steps b ON b.from_root = a.to_root AND b.from_rel = a.to_rel
		CROSS JOIN changes m ON m.id = b.change_id
		WHERE a.change_id = ?1 AND +a.to_root = ?2 AND m.id > ?1 AND m.library = ?3 AND m.kind = ?4 AND m.state = ?5)`,
		imported, model.RootLibrary, r.library, model.ChangeMove, model.StateApplied).Scan(&on)
	return on, err
}

// near is where changes that are to go back have to do with later ones: folder → the
// oldest of them.
type near struct {
	own    map[int64]bool
	oldest int64
	at     map[string]int64 // where the books were put
	left   map[string]int64 // what the moves left
	above  map[string]int64 // the folders above those
}

func newNear(changes []model.Change) near {
	out := near{own: map[int64]bool{}, oldest: math.MaxInt64, at: map[string]int64{}, left: map[string]int64{}, above: map[string]int64{}}
	note := func(in map[string]int64, folder string, id int64) {
		if known, ok := in[folder]; !ok || id < known {
			in[folder] = id
		}
	}
	for _, one := range changes {
		out.own[one.ID] = true
		if !one.Kind.ByFiles() {
			continue
		}
		out.oldest = min(out.oldest, one.ID)
		note(out.at, one.Folder, one.ID)
		if one.Kind != model.ChangeMove {
			continue
		}
		note(out.left, one.Replaces, one.ID)
		for up := path.Dir(one.Replaces); up != "."; up = path.Dir(up) {
			note(out.above, up, one.ID)
		}
	}
	return out
}

func (n near) has(one model.Change) bool {
	if n.own[one.ID] {
		return false
	}
	for _, folder := range []string{one.Folder, one.Replaces} {
		if first, ok := n.at[folder]; ok && first < one.ID {
			return true
		}
		if folder != "" && one.Kind != model.ChangeText && n.around(folder, one) {
			return true
		}
	}
	return false
}

// around says whether a folder a book came to or left is one a move left, or lies above
// or below it.
func (n near) around(folder string, one model.Change) bool {
	late := func(first int64, ok bool) bool { return ok && (first < one.ID || one.Kind == model.ChangeImport) }
	if first, ok := n.above[folder]; late(first, ok) {
		return true
	}
	for up := folder; up != "."; up = path.Dir(up) {
		if first, ok := n.left[up]; late(first, ok) {
			return true
		}
	}
	return false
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
// transaction. read has the folders to write anew, the one the change writes
// and the one it replaces (change.Replaces): a folder without an entry is gone,
// one that is not named stays as the catalogue has it.
func (r *Changes) Finish(change model.Change, read map[string]*model.Entry, now time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := end(tx, change); err != nil {
			return err
		}
		restore, err := follow(tx, change)
		if err != nil {
			return err
		}
		for folder, entry := range read {
			if err := keep(tx, folder, entry); err != nil {
				return err
			}
		}
		if err := restore(); err != nil {
			return err
		}
		return came(tx, change, now)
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
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if err := end(tx, change); err != nil {
			return err
		}
		return followLane(tx, change)
	})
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
	var joins, spared, doubts string
	err := row.Scan(&change.ID, &change.Library, &change.Kind, &change.Title, &change.Folder, &change.State, &change.Note, &change.Undoes, &created, &change.Origin, &change.Replaces, &joins, &change.Run, &spared, &doubts)
	change.Created = time.Unix(created, 0)
	if change.State == model.StateRunning && change.Note == cutNote {
		change.Cut, change.Note = true, "" // no text of a failure
	}
	if change.Proposed = spared != ""; err == nil && change.Proposed {
		err = json.Unmarshal([]byte(spared), &change.Spared)
	}
	if err == nil && doubts != "" {
		err = json.Unmarshal([]byte(doubts), &change.Doubts)
	}
	if err != nil || joins == "" {
		return change, err
	}
	return change, json.Unmarshal([]byte(joins), &change.Joins)
}

// Kept returns the tags of an album that nothing from MusicBrainz may write,
// see Albums.Keep.
func (r *Changes) Kept(folder string) ([]string, error) {
	return (&Albums{db: r.db}).Kept(folder)
}

// Pairings is Matches.Pairings, for the check before an import is carried out.
func (r *Changes) Pairings() (map[string]model.Pairing, error) {
	return (&Matches{db: r.db}).Pairings()
}
