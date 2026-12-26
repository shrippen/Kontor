package repos

import (
	"database/sql"

	"kontor/internal/db"
	"kontor/internal/model"
)

// SetMoves keeps the albums of a move, in place of any kept before.
func (r *Changes) SetMoves(moves []model.Relocating) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM moves"); err != nil {
			return err
		}
		insert, err := tx.Prepare("INSERT INTO moves (run, seq, folder, title, stamp, state, why) VALUES (?, ?, ?, ?, ?, ?, ?)")
		if err != nil {
			return err
		}
		defer insert.Close()

		for _, m := range moves {
			if _, err := insert.Exec(m.Run, m.Seq, m.Folder, m.Title, m.Stamp, m.State, m.Why); err != nil {
				return err
			}
		}
		return nil
	})
}

// Moves returns the albums of the move there is, in order.
func (r *Changes) Moves() ([]model.Relocating, error) {
	rows, err := r.db.Query("SELECT run, seq, folder, title, stamp, state, why FROM moves ORDER BY run, seq")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Relocating
	for rows.Next() {
		var m model.Relocating
		if err := rows.Scan(&m.Run, &m.Seq, &m.Folder, &m.Title, &m.Stamp, &m.State, &m.Why); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkMoved notes how one album of a move ended.
func (r *Changes) MarkMoved(run int64, seq int, state model.MoveState, why string) error {
	_, err := r.db.Exec("UPDATE moves SET state = ?, why = ? WHERE run = ? AND seq = ?", state, why, run, seq)
	return err
}

// DropMoves forgets the move of a run.
func (r *Changes) DropMoves(run int64) error {
	_, err := r.db.Exec("DELETE FROM moves WHERE run = ?", run)
	return err
}

// MovedFrom says whether a change of the run, which stands, took an album
// from the folder.
func (r *Changes) MovedFrom(run int64, folder string) (moved bool, err error) {
	err = r.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM changes
		WHERE run = ? AND replaces = ? AND library = ? AND state = ? AND kind = ?)`,
		run, folder, r.library, model.StateApplied, model.ChangeMove).Scan(&moved)
	return moved, err
}
