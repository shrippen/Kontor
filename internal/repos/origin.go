package repos

import (
	"cmp"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"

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
