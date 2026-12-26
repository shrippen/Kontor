package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Originals is the catalogue of backup: what its last scan found.
type Originals struct{ db *sql.DB }

// NewOriginals returns the store on d.
func NewOriginals(d *sql.DB) *Originals { return &Originals{db: d} }

// All returns every original, by name.
func (r *Originals) All() ([]model.Original, error) {
	rows, err := r.db.Query(`SELECT o.name, o.loose, o.problem, f.name, f.size, f.changed, f.touched, f.length_ms, f.estimated, f.said, f.problem
		FROM originals o LEFT JOIN original_files f ON f.original = o.name ORDER BY o.name, f.number`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Original
	for rows.Next() {
		var one model.Original
		var name, said, problem sql.NullString
		var size, changed, touched, length sql.NullInt64
		var estimated sql.NullBool
		if err := rows.Scan(&one.Name, &one.Loose, &one.Problem, &name, &size, &changed, &touched, &length, &estimated, &said, &problem); err != nil {
			return nil, err
		}
		if len(out) == 0 || out[len(out)-1].Name != one.Name {
			out = append(out, one)
		}
		if !name.Valid {
			continue // it holds no file
		}

		file := model.OriginalFile{
			File:   model.File{Name: name.String, Size: size.Int64, Changed: time.Unix(0, changed.Int64), Touched: time.Unix(0, touched.Int64)},
			Length: time.Duration(length.Int64) * time.Millisecond, Estimated: estimated.Bool, Problem: problem.String,
		}
		if err := json.Unmarshal([]byte(said.String), &file.Said); err != nil {
			return nil, err
		}
		last := &out[len(out)-1]
		last.Files = append(last.Files, file)
	}
	return out, rows.Err()
}

// Retired returns the names of the originals a change of any library moved to
// the trash and nobody took back.
func (r *Originals) Retired() ([]string, error) {
	prefix := model.Place{Root: model.RootBackup}.String() // of Change.Folder
	rows, err := r.db.Query("SELECT substr(folder, length(?1) + 1) FROM changes WHERE kind = ?2 AND state = ?3 AND instr(folder, ?1) = 1",
		prefix, model.ChangeShelve, model.StateApplied)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// Returned counts the originals an undo of any library has brought back.
func (r *Originals) Returned() (out int64, err error) {
	prefix := model.Place{Root: model.RootBackup}.String() // of Change.Folder
	err = r.db.QueryRow("SELECT count(*) FROM changes WHERE kind = ? AND state = ? AND instr(folder, ?) = 1",
		model.ChangeUndo, model.StateApplied, prefix).Scan(&out)
	return out, err
}

// Put replaces an original.
func (r *Originals) Put(one model.Original) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM originals WHERE name = ?", one.Name); err != nil {
			return err
		}
		if _, err := tx.Exec("INSERT INTO originals (name, loose, problem) VALUES (?, ?, ?)", one.Name, one.Loose, one.Problem); err != nil {
			return err
		}
		for i, file := range one.Files {
			said, _ := json.Marshal(file.Said) // plain texts
			if _, err := tx.Exec(`INSERT INTO original_files (original, number, name, size, changed, touched, length_ms, estimated, said, problem)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, one.Name, i, file.Name, file.Size, file.Changed.UnixNano(), file.Touched.UnixNano(),
				file.Length.Milliseconds(), file.Estimated, string(said), file.Problem); err != nil {
				return err
			}
		}
		return nil
	})
}

// Drop removes the originals that are gone.
func (r *Originals) Drop(names []string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, name := range names {
			for _, table := range []string{"originals", "original_checks"} {
				if _, err := tx.Exec("DELETE FROM "+table+" WHERE name = ?", name); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// Checks returns the last check of each original that had one, by name.
func (r *Originals) Checks() (map[string]model.OriginalCheck, error) {
	rows, err := r.db.Query("SELECT name, library, folder, verdict, file, checked, sources, m4b FROM original_checks")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.OriginalCheck{}
	for rows.Next() {
		var one model.OriginalCheck
		var at int64
		var sources, m4b string
		if err := rows.Scan(&one.Name, &one.Library, &one.Folder, &one.Verdict, &one.File, &at, &sources, &m4b); err != nil {
			return nil, err
		}
		one.At = time.Unix(0, at)
		var bad error
		if one.Sources, err = unpack(sources); err == nil {
			one.M4B, bad = unpack(m4b)
		}
		if err := errors.Join(err, bad); err != nil {
			return nil, err
		}
		out[one.Name] = one
	}
	return out, rows.Err()
}

// PutCheck replaces the check of an original.
func (r *Originals) PutCheck(one model.OriginalCheck) error {
	_, err := r.db.Exec("REPLACE INTO original_checks (name, library, folder, verdict, file, checked, sources, m4b) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		one.Name, one.Library, one.Folder, one.Verdict, one.File, one.At.UnixNano(), pack(one.Sources), pack(one.M4B))
	return err
}

// measured is a model.Measured as a row keeps it: JSON would replace what is no
// UTF-8 in a name, and the file would never be found again.
type measured struct {
	Name             []byte
	Size             int64
	Changed, Touched time.Time
	Length           time.Duration
}

func pack(files []model.Measured) string {
	var out []measured
	for _, f := range files {
		out = append(out, measured{Name: []byte(f.Name), Size: f.Size, Changed: f.Changed, Touched: f.Touched, Length: f.Length})
	}
	text, _ := json.Marshal(out) // bytes, numbers and times
	return string(text)
}

func unpack(text string) (out []model.Measured, err error) {
	var rows []measured
	if err := json.Unmarshal([]byte(text), &rows); err != nil {
		return nil, err
	}
	for _, f := range rows {
		file := model.File{Name: string(f.Name), Size: f.Size, Changed: f.Changed, Touched: f.Touched}
		out = append(out, model.Measured{File: file, Length: f.Length})
	}
	return out, nil
}
