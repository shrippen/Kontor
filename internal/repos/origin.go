package repos

import (
	"cmp"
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

// moment places a change in the order of execution: when it ended and, for
// those of one second or of before this was kept (0), its number.
type moment struct{ ended, id int64 }

// latest is after every change.
var latest = moment{math.MaxInt64, math.MaxInt64}

func (m moment) before(other moment) bool {
	return cmp.Or(cmp.Compare(m.ended, other.ended), cmp.Compare(m.id, other.id)) < 0
}

// stay is a time an album lay in a folder.
type stay struct {
	folder       string
	since, until moment
}

// ImportOf returns the import that stands and brought the album that is in a
// folder now, or 0: it follows the moves that brought it there. An album put
// there after the imported one left is not told by it.
func (r *Changes) ImportOf(folder string) (int64, error) {
	id, _, err := r.trace(folder, latest)
	return id, err
}

// trace is ImportOf before until, with where the album lay since then. until
// gets earlier with each move: there and back again ends too.
func (r *Changes) trace(folder string, until moment) (int64, []stay, error) {
	// The last change that brought an album to the folder or took one away.
	var last model.Change
	var at moment
	err := r.db.QueryRow(`SELECT id, kind, folder, ended FROM changes WHERE library = ?1 AND (folder = ?2 OR replaces = ?2)
		AND (kind IN (?3, ?4) OR kind = ?5 AND folder <> replaces) AND state = ?6 AND (ended, id) < (?7, ?8)
		ORDER BY ended DESC, id DESC LIMIT 1`,
		r.library, folder, model.ChangeImport, model.ChangeRemove, model.ChangeMove, model.StateApplied, until.ended, until.id).
		Scan(&last.ID, &last.Kind, &last.Folder, &at.ended)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, nil, err
	}
	at.id = last.ID

	from, err := r.cameFrom(folder, math.MaxInt64)
	if err != nil {
		return 0, nil, err
	}
	for _, one := range from {
		moved := moment{one.ended, one.change}
		if moved.before(at) || !moved.before(until) {
			continue
		}
		id, stays, err := r.trace(one.folder, moved)
		if err != nil || id != 0 {
			return id, append(stays, stay{folder, moved, until}), err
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
			AND (ended, id) > (?, ?) AND (ended, id) < (?, ?))`,
			r.library, s.folder, model.ChangeEdit, model.StateApplied, s.since.ended, s.since.id, s.until.ended, s.until.id).Scan(&is)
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
	ended  int64 // when the move did
	folder string
}

func (r *Changes) cameFrom(folder string, until int64) ([]origin, error) {
	// The names from "A/" on end before "A0", see BelowBusy.
	seen := map[origin]bool{}
	err := eachRow(r.db, `SELECT DISTINCT c.id, c.ended, s.from_rel, s.to_rel FROM steps s JOIN changes c ON c.id = s.change_id
		WHERE s.to_root = ? AND s.to_rel >= ? AND s.to_rel < ? AND s.from_root = ? AND c.library = ? AND c.kind = ? AND c.state = ? AND c.id <= ?`,
		[]any{model.RootLibrary, folder + "/", folder + "0", model.RootLibrary, r.library, model.ChangeMove, model.StateApplied, until}, func(row scanner) error {
			var id, ended int64
			var from, to string
			if err := row.Scan(&id, &ended, &from, &to); err != nil {
				return err
			}
			if path.Dir(to) == folder && path.Dir(from) != folder {
				seen[origin{change: id, ended: ended, folder: path.Dir(from)}] = true
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return slices.Collect(maps.Keys(seen)), nil
}
