package repos

import (
	"database/sql"
	"encoding/json"

	"kontor/internal/model"
)

// trashStates are those whose changes may have files in a trash: a preview
// moved nothing, an undone or failed change has its files back.
const trashStates = `IN ('applied', 'running', 'reverting', 'stuck')`

// Trashed returns the changes of all libraries that put files in a trash, with
// their names, newest first.
func (r *Changes) Trashed() ([]model.Trashed, error) {
	rows, err := r.db.Query(`SELECT c.id, c.library, c.kind, c.state, c.replaces <> '', s.from_root = ?, s.to_rel
		FROM changes c JOIN steps s ON s.change_id = c.id
		WHERE s.to_root = ? AND s.from_root <> ? AND c.state `+trashStates+` ORDER BY c.id DESC, s.seq`,
		model.RootBackup, model.RootTrash, model.RootTrash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Trashed
	for rows.Next() {
		var one model.Trashed
		var file string
		var retired bool
		if err := rows.Scan(&one.ID, &one.Library, &one.Kind, &one.State, &one.Replaced, &retired, &file); err != nil {
			return nil, err
		}
		if last := len(out) - 1; last < 0 || out[last].ID != one.ID {
			out = append(out, one)
		}
		last := &out[len(out)-1]
		last.Retired = last.Retired || retired
		last.Files = append(last.Files, file)
	}
	return out, rows.Err()
}

// TrashHeads returns all changes that may have files in a trash, newest first,
// without reading their steps: a page asks TrashPuts for those it needs.
func (r *Changes) TrashHeads() ([]model.Trashed, error) {
	rows, err := r.db.Query(`SELECT id, library, kind, state, replaces <> '', coalesce(undoes, 0) FROM changes
		WHERE state ` + trashStates + ` ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Trashed
	for rows.Next() {
		var one model.Trashed
		if err := rows.Scan(&one.ID, &one.Library, &one.Kind, &one.State, &one.Replaced, &one.Undoes); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// Undos returns, for each change an undo was begun of, the newest such undo,
// however it ended.
func (r *Changes) Undos() (map[int64]int64, error) {
	rows, err := r.db.Query(`SELECT undoes, max(id) FROM changes WHERE undoes IS NOT NULL AND state <> ? GROUP BY undoes`, model.StatePlanned)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[int64]int64{}
	for rows.Next() {
		var of, undo int64
		if err := rows.Scan(&of, &undo); err != nil {
			return nil, err
		}
		out[of] = undo
	}
	return out, rows.Err()
}

// TrashRetired tells which of these changes put files in a trash, and of each
// whether they were originals of backup; one that put none is missing. It reads
// no more of a change than its first such step: a page may ask it of all.
func (r *Changes) TrashRetired(ids []int64) (map[int64]bool, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	// The + keeps SQLite to the steps of the change: by the index of to_root it
	// would read all that ever went to a trash.
	rows, err := r.db.Query(`SELECT value, (SELECT from_root = ? FROM steps
		WHERE change_id = value AND +to_root = ? AND from_root <> ? LIMIT 1) FROM json_each(?)`,
		model.RootBackup, model.RootTrash, model.RootTrash, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		var retired sql.NullBool
		if err := rows.Scan(&id, &retired); err != nil {
			return nil, err
		}
		if retired.Valid {
			out[id] = retired.Bool
		}
	}
	return out, rows.Err()
}
