package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// batched has each change with the batch it is in. An undo belongs to the run
// of the change it takes back:
//
//	run 7: changes 1, 2, 3 ─► batch 7        undo 4 of 1, undo 5 of 2 ─► batch 7, back
//
// A preview changed nothing and is left out.
const batched = `SELECT c.id, c.library, c.state, c.note, coalesce(u.run, c.run) AS batch, u.id IS NOT NULL AS back, coalesce(u.kind, c.kind) AS what
	FROM changes c LEFT JOIN changes u ON c.kind = 'undo' AND u.id = c.undoes WHERE c.state <> 'planned'`

// Batches returns limit batches of all libraries after the first offset, that
// with the newest change first. A change of no run is a batch of its own.
func (r *Changes) Batches(limit, offset int) ([]model.BatchSum, error) {
	rows, err := r.db.Query(`SELECT max(id), library, batch, back AND batch > 0, max(what), count(*),
		sum(state = ?), sum(state = ?), sum(state = ?), sum(state = ?), sum(state = ? AND note = ?), sum(state IN (?, ?))
		FROM (`+batched+`) GROUP BY CASE batch WHEN 0 THEN id END, library, batch, back ORDER BY max(id) DESC LIMIT ? OFFSET ?`,
		model.StateApplied, model.StateUndone, model.StateFailed, model.StateStuck, model.StateRunning, cutNote, model.StateRunning, model.StateReverting, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.BatchSum
	for rows.Next() {
		var b model.BatchSum
		if err := rows.Scan(&b.Newest, &b.Library, &b.Run, &b.Back, &b.Kind, &b.Total, &b.Done, &b.Undone, &b.Failed, &b.Stuck, &b.Cut, &b.Busy); err != nil {
			return nil, err
		}
		b.Busy -= b.Cut
		out = append(out, b)
	}
	return out, rows.Err()
}

// OfBatch returns the numbers of limit changes of a batch after the first
// offset, newest first.
func (r *Changes) OfBatch(b model.Batch, limit, offset int) ([]int64, error) {
	return r.ids("SELECT id FROM ("+batched+") WHERE library = ? AND batch = ? AND back = ? ORDER BY id DESC LIMIT ? OFFSET ?", b.Library, b.Run, b.Back, limit, offset)
}

// Samples returns up to limit changes of each of these batches without their
// steps: first those that need the owner, then all others that do not stand,
// each the newest first.
func (r *Changes) Samples(batches []model.Batch, limit int) (map[model.Batch][]model.Change, error) {
	if len(batches) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(batches)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`SELECT batch, back, `+changeCols+` FROM changes JOIN (
			SELECT id AS at, batch, back, row_number() OVER (PARTITION BY library, batch, back
				ORDER BY CASE state WHEN ? THEN 0 WHEN ? THEN 0 WHEN ? THEN 2 WHEN ? THEN 3 ELSE 1 END, id DESC) AS place
			FROM (`+batched+`) WHERE (library, batch, back) IN (SELECT value ->> 'Library', value ->> 'Run', value ->> 'Back' FROM json_each(?))
		) ON at = id WHERE place <= ? ORDER BY place`, model.StateFailed, model.StateStuck, model.StateUndone, model.StateApplied, string(list), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[model.Batch][]model.Change{}
	for rows.Next() {
		var in model.Batch
		change, err := scanChange(prefixed{rows, []any{&in.Run, &in.Back}})
		if err != nil {
			return nil, err
		}
		in.Library = change.Library
		out[in] = append(out[in], change)
	}
	return out, rows.Err()
}

// Writers returns the newest change of any library that wrote each folder of
// these changes, itself or by replacing it, and still stands. Where none is
// newer than a change, Later finds nothing but what LaterTaken does: one query
// for a page in place of one for each line.
func (r *Changes) Writers(ids []int64) (map[string]int64, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`WITH asked AS (SELECT id, folder, replaces FROM changes WHERE id IN (SELECT value FROM json_each(?))),
			names AS (SELECT folder AS name FROM asked UNION SELECT replaces FROM asked WHERE replaces <> '')
		SELECT id, folder, replaces FROM changes WHERE id > (SELECT min(id) FROM asked) AND kind <> ? AND state = ?
			AND (folder IN (SELECT name FROM names) OR replaces IN (SELECT name FROM names)) ORDER BY id`, string(list), model.ChangeUndo, model.StateApplied)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int64{}
	for rows.Next() {
		var id int64
		var folder, replaced string
		if err := rows.Scan(&id, &folder, &replaced); err != nil {
			return nil, err
		}
		out[folder] = id
		if replaced != "" {
			out[replaced] = id
		}
	}
	return out, rows.Err()
}

// prefixed scans a row that has columns of its own before those of a change.
type prefixed struct {
	row   scanner
	first []any
}

func (p prefixed) Scan(dest ...any) error { return p.row.Scan(append(p.first, dest...)...) }

// HalfBack is the run of the newest undo if it was not taken back to the end:
// its newest change is undone and others stand. 0 for none. A run is taken back
// newest first, so one that was broken off looks like this, also after a kill.
func (r *Changes) HalfBack() (run int64, err error) {
	err = r.db.QueryRow(`WITH last AS (SELECT o.run FROM changes u JOIN changes o ON o.id = u.undoes
			WHERE u.library = ?1 AND u.kind = ?2 AND u.state = ?3 AND o.run <> 0 ORDER BY u.id DESC LIMIT 1),
		made AS (SELECT id, state FROM changes, last WHERE library = ?1 AND changes.run = last.run AND state IN (?3, ?4))
		SELECT coalesce((SELECT run FROM last WHERE (SELECT state FROM made ORDER BY id DESC LIMIT 1) = ?4
			AND EXISTS (SELECT 1 FROM made WHERE state = ?3)), 0)`,
		r.library, model.ChangeUndo, model.StateApplied, model.StateUndone).Scan(&run)
	return run, err
}
