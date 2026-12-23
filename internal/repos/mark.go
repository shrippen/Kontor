package repos

import (
	"database/sql"
	"errors"

	"kontor/internal/model"
)

// metaLibrary names the mark of the music in meta; those of the other
// libraries are "library:name".
const metaLibrary = "library"

// Mark keeps the mark by which Kontor knows its library: a disk that is
// not mounted, or another one, does not carry it.
type Mark struct {
	db   *sql.DB
	name string // in meta
}

// NewMark returns the store on d, for the music.
func NewMark(d *sql.DB) *Mark { return &Mark{db: d, name: metaLibrary} }

// Of returns the same store for another library.
func (r *Mark) Of(library string) *Mark {
	if library == model.MusicLibrary {
		return NewMark(r.db)
	}
	return &Mark{db: r.db, name: metaLibrary + ":" + library}
}

// Get returns the mark of the library, or "" before the first.
func (r *Mark) Get() (string, error) {
	var mark string
	err := r.db.QueryRow("SELECT value FROM meta WHERE name = ?", r.name).Scan(&mark)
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
// one. The first mark that is found is stored, unless it is known as that of
// another library: then both names lead to one folder.
func (r *Mark) Compare(found string) (Identity, error) {
	known, err := r.Get()
	switch {
	case err != nil:
		return LibraryOther, err
	case known == "" && found == "":
		return LibraryUnmarked, nil
	case known == "":
		taken, err := r.taken(found)
		if err != nil || taken {
			return LibraryOther, err
		}
		return LibraryKnown, r.Set(found)
	case known != found:
		return LibraryOther, nil
	}
	return LibraryKnown, nil
}

// taken says whether a library has this mark; asked while this one has none.
func (r *Mark) taken(mark string) (bool, error) {
	var taken bool
	err := r.db.QueryRow("SELECT EXISTS (SELECT 1 FROM meta WHERE (name = ? OR name LIKE ? || ':%') AND value = ?)", metaLibrary, metaLibrary, mark).Scan(&taken)
	return taken, err
}

// Set stores the mark.
func (r *Mark) Set(mark string) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", r.name, mark)
	return err
}
