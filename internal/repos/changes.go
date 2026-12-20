// Package repos holds the SQL.
package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Changes stores the plans, which are also the history.
type Changes struct{ db *sql.DB }

// NewChanges returns the store on d.
func NewChanges(d *sql.DB) *Changes { return &Changes{db: d} }

const changeCols = "id, kind, title, folder, state, note, coalesce(undoes, 0), created"

// Add stores a planned change and returns its number.
func (r *Changes) Add(change model.Change) (int64, error) {
	var id int64
	err := db.Tx(r.db, func(tx *sql.Tx) error {
		undoes := sql.NullInt64{Int64: change.Undoes, Valid: change.Undoes != 0}
		res, err := tx.Exec("INSERT INTO changes (kind, title, folder, state, undoes, created) VALUES (?, ?, ?, ?, ?, ?)",
			change.Kind, change.Title, change.Folder, change.State, undoes, change.Created.Unix())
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

func addStep(tx *sql.Tx, id int64, seq int, step model.Step) error {
	before, err := json.Marshal(step.Before)
	if err != nil {
		return err
	}
	after, err := json.Marshal(step.After)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO steps (change_id, seq, kind, from_root, from_rel, to_root, to_rel, size, before, after)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, seq, step.Kind, step.From.Root, step.From.Rel, step.To.Root, step.To.Rel, step.Size, string(before), string(after))
	return err
}

// Get returns one change with its steps; sql.ErrNoRows if there is none.
func (r *Changes) Get(id int64) (model.Change, error) {
	change, err := scanChange(r.db.QueryRow("SELECT "+changeCols+" FROM changes WHERE id = ?", id))
	if err != nil {
		return change, err
	}
	change.Steps, err = r.steps(id)
	return change, err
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

// Running returns the numbers of the changes a crash interrupted.
func (r *Changes) Running() ([]int64, error) {
	rows, err := r.db.Query("SELECT id FROM changes WHERE state = ? ORDER BY id", model.StateRunning)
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

// SetState moves a change on; note says why it failed.
func (r *Changes) SetState(id int64, state model.ChangeState, note string) error {
	_, err := r.db.Exec("UPDATE changes SET state = ?, note = ? WHERE id = ?", state, note, id)
	return err
}

// MarkDone logs that a step is on disk.
func (r *Changes) MarkDone(id int64, seq int) error {
	_, err := r.db.Exec("UPDATE steps SET done = 1 WHERE change_id = ? AND seq = ?", id, seq)
	return err
}

// Finish marks a change applied and brings the catalogue up to date, in one
// transaction. Without an album the folder is gone.
func (r *Changes) Finish(change model.Change, album *model.Album) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE changes SET state = ?, note = '' WHERE id = ?", model.StateApplied, change.ID); err != nil {
			return err
		}
		if change.Undoes != 0 {
			if _, err := tx.Exec("UPDATE changes SET state = ? WHERE id = ?", model.StateUndone, change.Undoes); err != nil {
				return err
			}
		}
		return putAlbum(tx, change.Folder, album)
	})
}

func (r *Changes) steps(id int64) ([]model.Step, error) {
	rows, err := r.db.Query(`SELECT kind, from_root, from_rel, to_root, to_rel, size, before, after, done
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
			&step.Size, &before, &after, &step.Done); err != nil {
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
	err := row.Scan(&change.ID, &change.Kind, &change.Title, &change.Folder, &change.State, &change.Note, &change.Undoes, &created)
	change.Created = time.Unix(created, 0)
	return change, err
}
