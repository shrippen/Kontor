package repos

import (
	"database/sql"
	"errors"
)

// metaLibrary names the library's mark in meta.
const metaLibrary = "library"

// Mark keeps the mark by which Kontor knows its library: a disk that is
// not mounted, or another one, does not carry it.
type Mark struct{ db *sql.DB }

// NewMark returns the store on d.
func NewMark(d *sql.DB) *Mark { return &Mark{db: d} }

// Get returns the mark of the library, or "" before the first.
func (r *Mark) Get() (string, error) {
	var mark string
	err := r.db.QueryRow("SELECT value FROM meta WHERE name = ?", metaLibrary).Scan(&mark)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return mark, err
}

// Set stores the mark.
func (r *Mark) Set(mark string) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", metaLibrary, mark)
	return err
}
