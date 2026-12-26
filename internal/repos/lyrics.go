package repos

import (
	"database/sql"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Lyrics keeps what searches for lyrics found, and the marks of tracks without
// singing.
type Lyrics struct{ db *sql.DB }

// NewLyrics returns the store on d.
func NewLyrics(d *sql.DB) *Lyrics { return &Lyrics{db: d} }

// Find is what a search found for one track.
type Find struct {
	Name   string // of the track
	Lyric  model.Lyric
	Sure   bool
	Failed string // the sources that did not answer
}

// PutFind stores, or replaces, what was found for a track.
func (r *Lyrics) PutFind(folder string, find Find) error {
	l := find.Lyric
	_, err := r.db.Exec(`INSERT OR REPLACE INTO lyric_finds (folder, name, source, text, sure, album, length, failed)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, folder, find.Name, l.Source, l.Text, find.Sure, l.Album, l.Length.Milliseconds(), find.Failed)
	return err
}

// Finds returns what was found for the tracks of an album, by track.
func (r *Lyrics) Finds(folder string) (map[string]Find, error) {
	rows, err := r.db.Query("SELECT name, source, text, sure, album, length, failed FROM lyric_finds WHERE folder = ?", folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]Find{}
	for rows.Next() {
		var find Find
		var length int64
		if err := rows.Scan(&find.Name, &find.Lyric.Source, &find.Lyric.Text, &find.Sure, &find.Lyric.Album, &length, &find.Failed); err != nil {
			return nil, err
		}
		find.Lyric.Length = time.Duration(length) * time.Millisecond
		out[find.Name] = find
	}
	return out, rows.Err()
}

// FoundPicked returns the picked albums for which texts were found.
func (r *Lyrics) FoundPicked() ([]model.FoundAlbum, error) {
	rows, err := r.db.Query(`SELECT folder, a.artist, a.title, sum(f.sure), sum(NOT f.sure)
		FROM lyric_finds f JOIN picked USING (folder) JOIN albums a USING (folder)
		WHERE f.text <> '' GROUP BY folder ORDER BY a.artist, a.title, folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.FoundAlbum
	for rows.Next() {
		var one model.FoundAlbum
		if err := rows.Scan(&one.Folder, &one.Artist, &one.Title, &one.Sure, &one.Unsure); err != nil {
			return nil, err
		}
		out = append(out, one)
	}
	return out, rows.Err()
}

// Drop forgets what was found for a track.
func (r *Lyrics) Drop(folder, name string) error {
	_, err := r.db.Exec("DELETE FROM lyric_finds WHERE folder = ? AND name = ?", folder, name)
	return err
}

// Marks returns the tracks of an album the owner, or beets, marked as
// instrumental.
func (r *Lyrics) Marks(folder string) (map[string]bool, error) {
	rows, err := r.db.Query("SELECT name FROM track_notes WHERE folder = ? AND instrumental = 1", folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out[name] = true
	}
	return out, rows.Err()
}

// SetMarks marks tracks of an album, or takes their marks back; with a mark,
// what was found for them is dropped.
func (r *Lyrics) SetMarks(folder string, names []string, mark model.Singing) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, name := range names {
			if mark == model.Sung {
				if _, err := tx.Exec("DELETE FROM track_notes WHERE folder = ? AND name = ?", folder, name); err != nil {
					return err
				}
				continue
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO track_notes (folder, name, instrumental) VALUES (?, ?, 1)", folder, name); err != nil {
				return err
			}
			if _, err := tx.Exec("DELETE FROM lyric_finds WHERE folder = ? AND name = ?", folder, name); err != nil {
				return err
			}
		}
		return nil
	})
}
