package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"math"

	"kontor/internal/model"
)

// Report is what an import was decided by (#291), nil if nothing was kept.
func (r *Changes) Report(id int64) (*model.ImportReport, error) {
	var text string
	err := r.db.QueryRow("SELECT report FROM changes WHERE id = ?", id).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) || err == nil && text == "" {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var report model.ImportReport
	return &report, json.Unmarshal([]byte(text), &report)
}

// ImportOf returns the import that stands and brought the album that is in a
// folder now, or 0: it follows the moves that brought it there. An album put
// there after the imported one left is not told by it.
func (r *Changes) ImportOf(folder string) (int64, error) {
	return r.importOf(folder, math.MaxInt64)
}

// importOf looks at the changes up to until, which each move lowers: there
// and back again ends too.
func (r *Changes) importOf(folder string, until int64) (int64, error) {
	// The newest change that brought an album to the folder or took one away.
	var last model.Change
	err := r.db.QueryRow(`SELECT id, kind, folder FROM changes WHERE library = ?1 AND (folder = ?2 OR replaces = ?2)
		AND (kind IN (?3, ?4) OR kind = ?5 AND folder <> replaces) AND state = ?6 AND id <= ?7 ORDER BY id DESC LIMIT 1`,
		r.library, folder, model.ChangeImport, model.ChangeRemove, model.ChangeMove, model.StateApplied, until).
		Scan(&last.ID, &last.Kind, &last.Folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}

	from, err := r.cameFrom(folder, until)
	if err != nil {
		return 0, err
	}
	for _, one := range from {
		if one.change < last.ID {
			continue
		}
		id, err := r.importOf(one.folder, one.change-1)
		if err != nil || id != 0 {
			return id, err
		}
	}
	if last.Kind == model.ChangeImport && last.Folder == folder {
		return last.ID, nil
	}
	return 0, nil
}

// EditedSince says whether tags of an album in folder were changed after the
// change id, and that stands.
func (r *Changes) EditedSince(folder string, id int64) (is bool, err error) {
	ids, err := r.OfFolder(folder)
	if err != nil {
		return false, err
	}
	for _, later := range ids {
		if later <= id {
			break // newest first
		}
		err = r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM changes WHERE id = ? AND kind = ? AND state = ?)",
			later, model.ChangeEdit, model.StateApplied).Scan(&is)
		if err != nil || is {
			return is, err
		}
	}
	return false, nil
}
