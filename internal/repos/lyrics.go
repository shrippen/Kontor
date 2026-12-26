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
	Name   string           // of the track
	Asked  model.LyricQuery // what was searched for
	Lyric  model.Lyric
	Sure   bool
	Failed string // the sources that did not answer
}

// PutFind stores, or replaces, what was found for a track. A track marked as
// instrumental, maybe while the search ran, keeps none.
func (r *Lyrics) PutFind(folder string, find Find) error {
	l, q := find.Lyric, find.Asked
	_, err := r.db.Exec(`INSERT OR REPLACE INTO lyric_finds
		(folder, name, source, text, sure, album, length, failed, asked_artist, asked_title, asked_album, asked_length)
		SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (SELECT 1 FROM track_notes WHERE folder = ? AND name = ? AND instrumental = 1)`,
		folder, find.Name, l.Source, l.Text, find.Sure, l.Album, l.Length.Milliseconds(), find.Failed,
		q.Artist, q.Title, q.Album, q.Length.Milliseconds(), folder, find.Name)
	return err
}

// Finds returns what was found for the tracks of an album, by track.
func (r *Lyrics) Finds(folder string) (map[string]Find, error) {
	rows, err := r.db.Query(`SELECT name, source, text, sure, album, length, failed,
		asked_artist, asked_title, asked_album, asked_length FROM lyric_finds WHERE folder = ?`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]Find{}
	for rows.Next() {
		var find Find
		var length, asked int64
		if err := rows.Scan(&find.Name, &find.Lyric.Source, &find.Lyric.Text, &find.Sure, &find.Lyric.Album, &length, &find.Failed,
			&find.Asked.Artist, &find.Asked.Title, &find.Asked.Album, &asked); err != nil {
			return nil, err
		}
		find.Lyric.Length = time.Duration(length) * time.Millisecond
		find.Asked.Length = time.Duration(asked) * time.Millisecond
		out[find.Name] = find
	}
	return out, rows.Err()
}

// PickedFind is a found text of a picked album, with its track as the
// catalogue has it now.
type PickedFind struct {
	Album  model.Album // folder, artist and title alone
	Track  model.TrackRow
	Find   Find // without source, album and length of the text
	Marked bool
}

// FoundPicked returns the texts found for the picked albums, by artist, album
// and track.
func (r *Lyrics) FoundPicked() ([]PickedFind, error) {
	rows, err := r.db.Query(`SELECT folder, a.artist, a.title, t.name, t.title, t.artist, t.length_ms, t.lyrics,
		f.text, f.sure, f.asked_artist, f.asked_title, f.asked_album, f.asked_length, coalesce(n.instrumental, 0)
		FROM lyric_finds f JOIN picked USING (folder) JOIN albums a USING (folder) JOIN tracks t USING (folder, name)
		LEFT JOIN track_notes n USING (folder, name)
		WHERE f.text <> '' ORDER BY a.artist, a.title, folder, t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PickedFind
	for rows.Next() {
		var one PickedFind
		var length, asked int64
		q := &one.Find.Asked
		if err := rows.Scan(&one.Album.Folder, &one.Album.Artist, &one.Album.Title, &one.Track.Name, &one.Track.Title,
			&one.Track.Artist, &length, &one.Track.Lyrics, &one.Find.Lyric.Text, &one.Find.Sure,
			&q.Artist, &q.Title, &q.Album, &asked, &one.Marked); err != nil {
			return nil, err
		}
		one.Track.Length = time.Duration(length) * time.Millisecond
		q.Length = time.Duration(asked) * time.Millisecond
		one.Find.Name = one.Track.Name
		out = append(out, one)
	}
	return out, rows.Err()
}

// PickedSides returns the names of the files of lyrics of the picked albums,
// by folder.
func (r *Lyrics) PickedSides() (map[string][]model.LyricFile, error) {
	rows, err := r.db.Query("SELECT folder, name FROM side_lyrics JOIN picked USING (folder)")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.LyricFile{}
	for rows.Next() {
		var folder string
		var file model.LyricFile
		if err := rows.Scan(&folder, &file.Name); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], file)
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
