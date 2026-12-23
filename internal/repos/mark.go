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

// Identity says whether a folder is the library Kontor knows.
type Identity int

const (
	LibraryKnown    Identity = iota
	LibraryUnmarked          // neither the folder has a mark nor Kontor one stored
	LibraryOther             // another one, or an empty mount point
)

// Compare holds the mark a folder carries, "" for none, against the stored
// one. The first mark that is found is stored.
func (r *Mark) Compare(found string) (Identity, error) {
	known, err := r.Get()
	switch {
	case err != nil:
		return LibraryOther, err
	case known == "" && found == "":
		return LibraryUnmarked, nil
	case known == "":
		return LibraryKnown, r.Set(found)
	case known != found:
		return LibraryOther, nil
	}
	return LibraryKnown, nil
}

// Set stores the mark.
func (r *Mark) Set(mark string) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", metaLibrary, mark)
	return err
}
