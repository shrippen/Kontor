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

	"kontor/internal/model"
)

// ErrReport means a kept report cannot be read.
var ErrReport = errors.New("unreadable import report")

// Report is what an import was decided by (#291), nil if nothing was kept.
func (r *Changes) Report(id int64) (*model.ImportReport, error) {
	var text string
	err := r.db.QueryRow("SELECT report FROM reports WHERE change_id = ?", id).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var report model.ImportReport
	if err := json.Unmarshal([]byte(text), &report); err != nil {
		return nil, fmt.Errorf("%w of change %d: %w", ErrReport, id, err)
	}
	return &report, nil
}

// latest is after the turn of every change.
const latest = math.MaxInt64

// stay is a time an album lay in a folder.
type stay struct {
	folder       string
	since, until int64 // turns
}

// ImportOf returns the import that stands and brought the album that is in a
// folder now, or 0: it follows the moves that brought it there. An album put
// there after the imported one left is not told by it.
func (r *Changes) ImportOf(folder string) (int64, error) {
	id, _, err := r.trace(folder, latest)
	return id, err
}

// lastBrought is the last change that brought an album to a folder or took one
// away. + keeps state off its index: most changes are applied, few of the folder.
const lastBrought = `SELECT id, kind, folder, turn FROM changes WHERE library = ?1 AND (folder = ?2 OR replaces <> '' AND replaces = ?2)
	AND (kind IN (?3, ?4) OR kind = ?5 AND folder <> replaces) AND +state = ?6 AND turn < ?7
	ORDER BY turn DESC LIMIT 1`

// trace is ImportOf before the turn until, with where the album lay since then. until
// gets earlier with each move: there and back again ends too.
func (r *Changes) trace(folder string, until int64) (int64, []stay, error) {
	// The last change that brought an album to the folder or took one away.
	var last model.Change
	var at int64
	err := r.db.QueryRow(lastBrought,
		r.library, folder, model.ChangeImport, model.ChangeRemove, model.ChangeMove, model.StateApplied, until).
		Scan(&last.ID, &last.Kind, &last.Folder, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}

	from, err := r.cameFrom(folder, math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	for _, one := range from {
		if one.turn < at || one.turn >= until {
			continue
		}
		id, stays, err := r.trace(one.folder, one.turn)
		if err != nil || id != 0 {
			return id, append(stays, stay{folder, one.turn, until}), err
		}
	}
	if last.Kind == model.ChangeImport && last.Folder == folder {
		return last.ID, []stay{{folder, at, until}}, nil
	}
	return 0, nil, nil
}

// EditedSince says whether tags of the album in folder were changed after the
// change id brought it in, and that stands.
func (r *Changes) EditedSince(folder string, id int64) (is bool, err error) {
	found, stays, err := r.trace(folder, latest)
	if err != nil || found != id {
		return false, err
	}
	for _, s := range stays {
		err = r.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM changes WHERE library = ? AND folder = ? AND kind = ? AND state = ?
			AND turn > ? AND turn < ?)`,
			r.library, s.folder, model.ChangeEdit, model.StateApplied, s.since, s.until).Scan(&is)
		if err != nil || is {
			return is, err
		}
	}
	return false, nil
}

// OfFolder returns the numbers of the changes that write or replace a
// library folder, that which ended last first; a shelve's folder is one of the inbox. A
// preview is left out: it changed nothing. An album a move brought there
// keeps the changes made where it was before.
func (r *Changes) OfFolder(folder string) ([]int64, error) {
	found, seen := map[int64]bool{}, map[string]bool{}
	if err := r.ofFolder(folder, math.MaxInt64, found, seen); err != nil {
		return nil, err
	}
	list, err := json.Marshal(slices.Collect(maps.Keys(found)))
	if err != nil {
		return nil, err
	}
	return r.ids("SELECT id FROM changes c WHERE id IN (SELECT value FROM json_each(?)) ORDER BY "+byEnd+" DESC, id DESC", string(list))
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
	turn   int64 // of the move
	folder string
}

func (r *Changes) cameFrom(folder string, until int64) ([]origin, error) {
	// The names from "A/" on end before "A0", see BelowBusy.
	seen := map[origin]bool{}
	err := eachRow(r.db, `SELECT DISTINCT c.id, c.turn, s.from_rel, s.to_rel FROM steps s JOIN changes c ON c.id = s.change_id
		WHERE s.to_root = ? AND s.to_rel >= ? AND s.to_rel < ? AND s.from_root = ? AND c.library = ? AND c.kind = ? AND c.state = ? AND c.id <= ?`,
		[]any{model.RootLibrary, folder + "/", folder + "0", model.RootLibrary, r.library, model.ChangeMove, model.StateApplied, until}, func(row scanner) error {
			var id, turn int64
			var from, to string
			if err := row.Scan(&id, &turn, &from, &to); err != nil {
				return err
			}
			if path.Dir(to) == folder && path.Dir(from) != folder {
				seen[origin{change: id, turn: turn, folder: path.Dir(from)}] = true
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return slices.Collect(maps.Keys(seen)), nil
}
