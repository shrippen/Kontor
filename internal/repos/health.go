package repos

import (
	"database/sql"
	"errors"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Health keeps what was last measured for the page on health.
type Health struct{ db *sql.DB }

// NewHealth returns the store.
func NewHealth(d *sql.DB) *Health { return &Health{db: d} }

// SetPlaces replaces all measured folders.
func (r *Health) SetPlaces(places []model.HealthPlace) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM health_places"); err != nil {
			return err
		}
		for _, p := range places {
			if _, err := tx.Exec("INSERT INTO health_places (name, state, disk, free, memory) VALUES (?, ?, ?, ?, ?)",
				p.Name, p.State, int64(p.Disk), p.Free, p.Memory); err != nil {
				return err
			}
		}
		return nil
	})
}

// Places returns the folders of the last measuring, by name.
func (r *Health) Places() (map[string]model.HealthPlace, error) {
	rows, err := r.db.Query("SELECT name, state, disk, free, memory FROM health_places")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.HealthPlace{}
	for rows.Next() {
		var p model.HealthPlace
		var disk int64
		if err := rows.Scan(&p.Name, &p.State, &disk, &p.Free, &p.Memory); err != nil {
			return nil, err
		}
		p.Disk = uint64(disk)
		out[p.Name] = p
	}
	return out, rows.Err()
}

// SetDay sets the value of a day, over one of the same day.
func (r *Health) SetDay(name, day string, value int64) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO health_days (name, day, value) VALUES (?, ?, ?)", name, day, value)
	return err
}

// CountDay adds one to the value of a day.
func (r *Health) CountDay(name, day string) error {
	_, err := r.db.Exec(`INSERT INTO health_days (name, day, value) VALUES (?, ?, 1)
		ON CONFLICT (name, day) DO UPDATE SET value = value + 1`, name, day)
	return err
}

// Days returns the values of a name, oldest first.
func (r *Health) Days(name string) ([]model.HealthDay, error) {
	rows, err := r.db.Query("SELECT day, value FROM health_days WHERE name = ? ORDER BY day", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.HealthDay
	for rows.Next() {
		var d model.HealthDay
		if err := rows.Scan(&d.Day, &d.Value); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DropDays forgets the values of the days before this one.
func (r *Health) DropDays(before string) error {
	_, err := r.db.Exec("DELETE FROM health_days WHERE day < ?", before)
	return err
}

// SetNote keeps a number under a name.
func (r *Health) SetNote(name string, value int64) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO health_notes (name, value) VALUES (?, ?)", name, value)
	return err
}

// Note returns the number of a name; ok false: none is kept.
func (r *Health) Note(name string) (value int64, ok bool, err error) {
	err = r.db.QueryRow("SELECT value FROM health_notes WHERE name = ?", name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return value, err == nil, err
}

// SetScan keeps how the last scan of a library ended.
func (r *Health) SetScan(s model.HealthScan) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO health_scans (library, ended, problem, items, read, gone) VALUES (?, ?, ?, ?, ?, ?)",
		s.Library, s.Ended.Unix(), s.Problem, s.Items, s.Read, s.Gone)
	return err
}

// Scans returns the last scan of each library.
func (r *Health) Scans() (map[string]model.HealthScan, error) {
	rows, err := r.db.Query("SELECT library, ended, problem, items, read, gone FROM health_scans")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.HealthScan{}
	for rows.Next() {
		var s model.HealthScan
		var ended int64
		if err := rows.Scan(&s.Library, &ended, &s.Problem, &s.Items, &s.Read, &s.Gone); err != nil {
			return nil, err
		}
		s.Ended = time.Unix(ended, 0)
		out[s.Library] = s
	}
	return out, rows.Err()
}

// Answered keeps when a service last answered.
func (r *Health) Answered(name model.OutsideService, at time.Time) error {
	_, err := r.db.Exec(`INSERT INTO health_outside (name, ok) VALUES (?1, ?2)
		ON CONFLICT (name) DO UPDATE SET ok = ?2`, name, at.Unix())
	return err
}

// Unanswered keeps the last failure of a service.
func (r *Health) Unanswered(name model.OutsideService, at time.Time, problem model.OutsideProblem, status int) error {
	_, err := r.db.Exec(`INSERT INTO health_outside (name, failed, problem, status) VALUES (?1, ?2, ?3, ?4)
		ON CONFLICT (name) DO UPDATE SET failed = ?2, problem = ?3, status = ?4`, name, at.Unix(), problem, status)
	return err
}

// Outside returns what was last heard of each service.
func (r *Health) Outside() (map[model.OutsideService]model.Outside, error) {
	rows, err := r.db.Query("SELECT name, ok, failed, problem, status FROM health_outside")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[model.OutsideService]model.Outside{}
	for rows.Next() {
		var o model.Outside
		var ok, failed int64
		if err := rows.Scan(&o.Name, &ok, &failed, &o.Problem, &o.Status); err != nil {
			return nil, err
		}
		o.OK, o.Failed = since(ok), since(failed)
		out[o.Name] = o
	}
	return out, rows.Err()
}

// since is the time of a column that holds 0 for never.
func since(unix int64) time.Time {
	if unix == 0 {
		return time.Time{}
	}
	return time.Unix(unix, 0)
}
