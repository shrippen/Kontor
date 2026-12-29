package repos

import (
	"database/sql"
	"errors"
	"strings"

	"kontor/internal/db"
	"kontor/internal/model"
)

// metaLibrary names the mark of the music in meta; those of the other
// libraries are "library:name".
const metaLibrary = "library"

// metaInbox names the mark of the inbox in meta.
const metaInbox = "inbox"

// ofLibraries picks the marks in meta; its two arguments are metaLibrary.
const ofLibraries = "(name = ? OR name LIKE ? || ':%')"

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

// Inbox returns the same store for the inbox, which all libraries share.
func (r *Mark) Inbox() *Mark { return &Mark{db: r.db, name: metaInbox} }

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
	LibraryUnmarked          // Kontor has no mark stored; from Compare: nor has the folder one
	LibraryOther             // another one, or an empty mount point
)

// Check holds the mark a folder carries, "" for none, against the stored one.
// It stores nothing.
func (r *Mark) Check(found string) (Identity, error) {
	known, err := r.Get()
	switch {
	case err != nil:
		return LibraryOther, err
	case known == "":
		return LibraryUnmarked, nil
	case known != found:
		return LibraryOther, nil
	}
	return LibraryKnown, nil
}

// Compare is Check that stores the first mark that is found, unless it is known
// as that of another library: then both names lead to one folder.
func (r *Mark) Compare(found string) (Identity, error) {
	is, err := r.Check(found)
	if err != nil || is != LibraryUnmarked || found == "" {
		return is, err
	}
	others, err := r.Holders(found)
	if err != nil || len(others) > 0 {
		return LibraryOther, err
	}
	return LibraryKnown, r.Set(found)
}

// Holders returns the other libraries this mark is stored for, also those
// kontor.yaml no longer names.
func (r *Mark) Holders(mark string) ([]string, error) {
	return collect(r.db, "SELECT name FROM meta WHERE "+ofLibraries+" AND value = ? AND name <> ? ORDER BY name",
		[]any{metaLibrary, metaLibrary, mark, r.name}, func(row scanner) (string, error) {
			name, err := single[string](row)
			if name == metaLibrary {
				return model.MusicLibrary, err
			}
			return strings.TrimPrefix(name, metaLibrary+":"), err
		})
}

// Set stores the mark, and drops it for any other library: it belongs to one.
func (r *Mark) Set(mark string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM meta WHERE "+ofLibraries+" AND value = ?", metaLibrary, metaLibrary, mark); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", r.name, mark)
		return err
	})
}
