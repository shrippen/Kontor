package repos

import (
	"database/sql"

	"kontor/internal/model"
)

// Jobs keeps the jobs of the queues that outlive a restart.
type Jobs struct{ db *sql.DB }

// NewJobs returns the store.
func NewJobs(db *sql.DB) *Jobs { return &Jobs{db: db} }

// Add keeps a job behind all others of its queue and returns its place.
func (r *Jobs) Add(queue, kind, key string, data []byte) (seq int64, err error) {
	err = r.db.QueryRow(`INSERT INTO jobs (queue, seq, kind, key, data)
		SELECT ?, coalesce(max(seq), 0) + 1, ?, ?, ? FROM jobs WHERE queue = ? RETURNING seq`,
		queue, kind, key, string(data), queue).Scan(&seq)
	return seq, err
}

// Try counts that a job began.
func (r *Jobs) Try(queue string, seq int64) error {
	_, err := r.db.Exec("UPDATE jobs SET tries = tries + 1 WHERE queue = ? AND seq = ?", queue, seq)
	return err
}

// Untry takes a Try back.
func (r *Jobs) Untry(queue string, seq int64) error {
	_, err := r.db.Exec("UPDATE jobs SET tries = max(tries - 1, 0) WHERE queue = ? AND seq = ?", queue, seq)
	return err
}

// Drop forgets a job.
func (r *Jobs) Drop(queue string, seq int64) error {
	_, err := r.db.Exec("DELETE FROM jobs WHERE queue = ? AND seq = ?", queue, seq)
	return err
}

// List returns the jobs of a queue in their order.
func (r *Jobs) List(queue string) ([]model.StoredJob, error) {
	rows, err := r.db.Query("SELECT seq, kind, key, data, tries FROM jobs WHERE queue = ? ORDER BY seq", queue)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.StoredJob
	for rows.Next() {
		var j model.StoredJob
		if err := rows.Scan(&j.Seq, &j.Kind, &j.Key, &j.Data, &j.Tries); err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
