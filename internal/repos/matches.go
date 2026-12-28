package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"kontor/internal/model"
)

// Matches holds what the last search found for each inbox folder.
type Matches struct{ db *sql.DB }

// NewMatches returns the store on d.
func NewMatches(d *sql.DB) *Matches { return &Matches{db: d} }

// Set stores, or replaces, what a search found for one folder.
func (r *Matches) Set(f model.Found) error {
	candidates, err := json.Marshal(f.Candidates)
	if err != nil {
		return err
	}
	sound, err := json.Marshal(f.Sound)
	if err != nil {
		return err
	}
	albums, err := json.Marshal(f.Albums)
	if err != nil {
		return err
	}
	damaged, err := json.Marshal(f.Damaged)
	if err != nil {
		return err
	}
	misnamed, err := json.Marshal(f.Misnamed)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`INSERT OR REPLACE INTO matches (folder, changed, files, bytes, searched, candidates, problem, sound, existing, albums, damaged, tries, unheard, misnamed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, f.Folder, f.Changed.UnixNano(), f.Files, f.Bytes, f.Searched.UnixNano(), candidates, f.Problem, sound, f.Existing, albums, damaged, f.Tries, f.Unheard, misnamed)
	return err
}

// SetDamaged sets the damaged files of a stored search that was made
// before they were looked for (E-13), and nothing else.
func (r *Matches) SetDamaged(folder string, damaged []model.Damaged) error {
	data, err := json.Marshal(damaged)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE matches SET damaged = ? WHERE folder = ? AND CAST(damaged AS TEXT) IN ('', 'null')", string(data), folder)
	return err
}

// SetMisnamed is SetDamaged for the files with a wrong ending (#288).
func (r *Matches) SetMisnamed(folder string, misnamed []model.Misnamed) error {
	data, err := json.Marshal(misnamed)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE matches SET misnamed = ? WHERE folder = ? AND CAST(misnamed AS TEXT) IN ('', 'null')", string(data), folder)
	return err
}

// SetSearch replaces what the search in the row before found, and nothing
// else. A row that is gone, was searched or got another problem meanwhile
// is left as it is.
func (r *Matches) SetSearch(before, f model.Found) error {
	candidates, err := json.Marshal(f.Candidates)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE matches SET searched = ?, tries = ?, candidates = ?, problem = ?, existing = ?, unheard = ? WHERE folder = ? AND searched = ? AND problem = ?",
		f.Searched.UnixNano(), f.Tries, candidates, f.Problem, f.Existing, f.Unheard, before.Folder, before.Searched.UnixNano(), before.Problem)
	return err
}

// noAlbums is a list of no albums: of a folder that was read and names none, or
// of one an earlier search could not read (#206). Only the latter has no sound.
const noAlbums = "[]"

// SetAlbums sets the albums of a stored search that has none (E-12), with the
// sound read with them, and nothing else. Both at once: "[]" with a sound says
// the folder names no album. A row that is gone, already known, or was searched
// or got another problem since before is left as it is.
func (r *Matches) SetAlbums(before, read model.Found) error {
	albums, err := json.Marshal(read.Albums)
	if err != nil {
		return err
	}
	sound, err := json.Marshal(read.Sound)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("UPDATE matches SET albums = ?, sound = ? WHERE folder = ? AND searched = ? AND problem = ? AND CAST(albums AS TEXT) IN ('', 'null', ?)",
		string(albums), sound, before.Folder, before.Searched.UnixNano(), before.Problem, noAlbums)
	return err
}

// SetFiles sets the albums of a stored search of several albums that was
// made before their files were kept (E-12), and nothing else.
func (r *Matches) SetFiles(folder string, albums []model.Group) error {
	data, err := json.Marshal(albums)
	if err != nil {
		return err
	}
	_, err = r.db.Exec(`UPDATE matches SET albums = ? WHERE folder = ? AND CAST(albums AS TEXT) NOT LIKE '%"Files":%'`, string(data), folder)
	return err
}

// Candidates are the releases of a folder's search, best first; none without one.
func (r *Matches) Candidates(folder string) (out []model.Candidate, err error) {
	var text string
	err = r.db.QueryRow("SELECT candidates FROM matches WHERE folder = ?", folder).Scan(&text)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal([]byte(text), &out)
}

// Folders returns the folders with a search, without what it found.
func (r *Matches) Folders() (out []string, err error) {
	rows, err := r.db.Query("SELECT folder FROM matches")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out = append(out, folder)
	}
	return out, rows.Err()
}

// All returns what was found, by folder.
func (r *Matches) All() (map[string]model.Found, error) {
	rows, err := r.db.Query("SELECT folder, changed, files, bytes, searched, candidates, problem, sound, existing, albums, damaged, tries, unheard, before_m4b, misnamed FROM matches")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Found{}
	for rows.Next() {
		var f model.Found
		var changed, searched int64
		var candidates, sound, albums, damaged, misnamed string
		if err := rows.Scan(&f.Folder, &changed, &f.Files, &f.Bytes, &searched, &candidates, &f.Problem, &sound, &f.Existing, &albums, &damaged, &f.Tries, &f.Unheard, &f.BeforeM4B, &misnamed); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(candidates), &f.Candidates); err != nil {
			return nil, err
		}
		if sound != "" {
			if err := json.Unmarshal([]byte(sound), &f.Sound); err != nil {
				return nil, err
			}
		}
		if albums != "" && (albums != noAlbums || f.Sound.Tracks > 0) { // else not known
			if err := json.Unmarshal([]byte(albums), &f.Albums); err != nil {
				return nil, err
			}
		}
		if damaged != "" { // old rows: not known
			if err := json.Unmarshal([]byte(damaged), &f.Damaged); err != nil {
				return nil, err
			}
		}
		if misnamed != "" { // old rows: not looked at
			if err := json.Unmarshal([]byte(misnamed), &f.Misnamed); err != nil {
				return nil, err
			}
		}
		f.Changed, f.Searched = time.Unix(0, changed), time.Unix(0, searched)
		out[f.Folder] = f
	}
	return out, rows.Err()
}

// Drop forgets the folders that left the inbox.
func (r *Matches) Drop(folders []string) error {
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, folder := range folders {
		if _, err := tx.Exec("DELETE FROM matches WHERE folder = ?", folder); err != nil {
			return err
		}
		if _, err := tx.Exec("DELETE FROM pairings WHERE folder = ?", folder); err != nil {
			return err
		}
	}
	return tx.Commit()
}
