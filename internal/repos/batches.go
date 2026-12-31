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
// A preview changed nothing and is left out. hit says whether the filter fits
// the change; its arguments come first, see hitBy.
func batched(hit string) string {
	return `SELECT c.id, c.library, c.state, c.note, coalesce(u.run, c.run) AS batch, u.id IS NOT NULL AS back, coalesce(u.kind, c.kind) AS what,
	` + byEnd + ` AS moment, ` + hit + ` AS hit
	FROM changes c LEFT JOIN changes u ON c.kind = 'undo' AND u.id = c.undoes WHERE c.state <> 'planned'`
}

// latestOf is, of a group, the change that ended last, by its number within a
// second: time and number as one text, of fixed width.
const latestOf = "max(printf('%012d%019d', moment, id))"

// Batches returns limit batches of all libraries after the first offset, that
// with the latest change first. A change of no run is a batch of its own. Of
// the filter a batch needs one change that fits; it is counted whole.
func (r *Changes) Batches(f model.ChangeFilter, limit, offset int) ([]model.BatchSum, error) {
	hit, args := hitBy(f)
	args = append([]any{model.StateApplied, model.StateUndone, model.StateFailed, model.StateStuck, model.StateRunning, cutNote, model.StateRunning, model.StateReverting}, args...)
	return collect(r.db, `SELECT CAST(substr(`+latestOf+`, 13) AS INTEGER), library, batch, back AND batch > 0, max(what), count(*),
		sum(state = ?), sum(state = ?), sum(state = ?), sum(state = ?), sum(state = ? AND note = ?), sum(state IN (?, ?)), sum(hit)
		FROM (`+batched(hit)+`) GROUP BY CASE batch WHEN 0 THEN id END, library, batch, back HAVING sum(hit) > 0 ORDER BY `+latestOf+` DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset), func(row scanner) (model.BatchSum, error) {
			var b model.BatchSum
			if err := row.Scan(&b.Newest, &b.Library, &b.Run, &b.Back, &b.Kind, &b.Total, &b.Done, &b.Undone, &b.Failed, &b.Stuck, &b.Cut, &b.Busy, &b.Hits); err != nil {
				return b, err
			}
			b.Busy -= b.Cut
			return b, nil
		})
}

// OfBatch returns the numbers of limit changes of a batch after the first
// offset, that which ended last first.
func (r *Changes) OfBatch(b model.Batch, limit, offset int) ([]int64, error) {
	return r.ids("SELECT id FROM ("+batched("1")+") WHERE library = ? AND batch = ? AND back = ? ORDER BY moment DESC, id DESC LIMIT ? OFFSET ?", b.Library, b.Run, b.Back, limit, offset)
}

// Samples returns up to limit changes of each of these batches without their
// steps: first those that need the owner, then all others that do not stand,
// each the latest first. Only those that fit the filter.
func (r *Changes) Samples(f model.ChangeFilter, batches []model.Batch, limit int) (map[model.Batch][]model.Change, error) {
	if len(batches) == 0 {
		return nil, nil
	}
	list, err := json.Marshal(batches)
	if err != nil {
		return nil, err
	}
	hit, args := hitBy(f)
	args = append([]any{model.StateFailed, model.StateStuck, model.StateUndone, model.StateApplied}, args...)

	out := map[model.Batch][]model.Change{}
	err = eachRow(r.db, `SELECT batch, back, `+changeCols+` FROM changes JOIN (
			SELECT id AS at, batch, back, row_number() OVER (PARTITION BY library, batch, back
				ORDER BY CASE state WHEN ? THEN 0 WHEN ? THEN 0 WHEN ? THEN 2 WHEN ? THEN 3 ELSE 1 END, moment DESC, id DESC) AS place
			FROM (`+batched(hit)+`) WHERE hit AND (library, batch, back) IN (SELECT value ->> 'Library', value ->> 'Run', value ->> 'Back' FROM json_each(?))
		) ON at = id WHERE place <= ? ORDER BY place`,
		append(args, string(list), limit), func(row scanner) error {
			var in model.Batch
			change, err := scanChange(prefixed{row, []any{&in.Run, &in.Back}})
			if err != nil {
				return err
			}
			in.Library = change.Library
			out[in] = append(out[in], change)
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Writers returns the change of any library carried out last of those that wrote
// each folder of these changes, itself or by replacing it, and still stand.
// Where that is the change itself, or none, Later finds nothing but what LaterTaken does: one query
// for a page in place of one for each line.
func (r *Changes) Writers(ids []int64) (map[string]int64, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, err
	}
	out := map[string]int64{}
	err = eachRow(r.db, `WITH asked AS (SELECT id, folder, replaces FROM changes WHERE id IN (SELECT value FROM json_each(?))),
			names AS (SELECT folder AS name FROM asked UNION SELECT replaces FROM asked WHERE replaces <> '')
		SELECT id, folder, replaces FROM changes WHERE kind <> ? AND +state = ?
			AND (folder IN (SELECT name FROM names) OR replaces <> '' AND replaces IN (SELECT name FROM names)) ORDER BY turn, id`,
		[]any{string(list), model.ChangeUndo, model.StateApplied}, func(row scanner) error {
			var id int64
			var folder, replaced string
			if err := row.Scan(&id, &folder, &replaced); err != nil {
				return err
			}
			out[folder] = id
			if replaced != "" {
				out[replaced] = id
			}
			return nil
		})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// prefixed scans a row that has columns of its own before those of a change.
type prefixed struct {
	row   scanner
	first []any
}

func (p prefixed) Scan(dest ...any) error { return p.row.Scan(append(p.first, dest...)...) }
