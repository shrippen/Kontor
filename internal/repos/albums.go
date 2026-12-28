package repos

import (
	"database/sql"
	"encoding/json"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Albums is the catalogue: what the last scan found.
type Albums struct{ db *sql.DB }

// NewAlbums returns the store on d.
func NewAlbums(d *sql.DB) *Albums { return &Albums{db: d} }

const albumCols = `folder, artist, title, comment, year, original_year, type, label, country, genre,
	release_id, codec, cover, length_ms, tracks, expected, lyrics, synced, instrumental, bit_depth, problems`

// Get returns the album in a folder; sql.ErrNoRows if there is none.
func (r *Albums) Get(folder string) (model.Album, error) {
	return scanAlbum(r.db.QueryRow("SELECT "+albumCols+" FROM albums WHERE folder = ?", folder))
}

// All returns every album, by artist, year and title.
func (r *Albums) All() ([]model.Album, error) {
	rows, err := r.db.Query("SELECT " + albumCols + " FROM albums ORDER BY artist, year, title, folder")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Album
	for rows.Next() {
		album, err := scanAlbum(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, album)
	}
	return out, rows.Err()
}

// Folders returns the folder of every album.
func (r *Albums) Folders() ([]string, error) {
	return r.folders("SELECT folder FROM albums")
}

// OfRelease returns the folders of the albums of a MusicBrainz release.
func (r *Albums) OfRelease(releaseID string) ([]string, error) {
	if releaseID == "" {
		return nil, nil
	}
	return r.folders("SELECT folder FROM albums WHERE release_id = ? ORDER BY folder", releaseID)
}

// Names calls each with the folder, artist and title of every album.
func (r *Albums) Names(each func(folder, artist, title string)) error {
	rows, err := r.db.Query("SELECT folder, artist, title FROM albums ORDER BY folder")
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var folder, artist, title string
		if err := rows.Scan(&folder, &artist, &title); err != nil {
			return err
		}
		each(folder, artist, title)
	}
	return rows.Err()
}

// Below returns the folders of the albums that lie in a subfolder of folder.
func (r *Albums) Below(folder string) ([]string, error) {
	return r.folders("SELECT folder FROM albums WHERE substr(folder, 1, length(?)) = ? ORDER BY folder", folder+"/", folder+"/")
}

// Colors returns the colour of the cover of each of these folders that has one.
func (r *Albums) Colors(folders []string) (map[string]string, error) {
	list, err := hexNames(folders)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query("SELECT folder, color FROM covers WHERE folder IN ("+namesAsked+")", list)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var folder, color string
		if err := rows.Scan(&folder, &color); err != nil {
			return nil, err
		}
		out[folder] = color
	}
	return out, rows.Err()
}

// Faces returns how lists show the albums in these folders, by folder.
func (r *Albums) Faces(folders []string) (map[string]model.Face, error) {
	return faces(r.db, "SELECT folder, title, artist, coalesce(color, '') FROM albums LEFT JOIN covers USING (folder) WHERE folder IN ("+namesAsked+")", folders)
}

// faces reads folder, title, by whom and colour with a query that takes the
// folders as namesAsked does.
func faces(d *sql.DB, query string, folders []string, args ...any) (map[string]model.Face, error) {
	list, err := hexNames(folders)
	if err != nil {
		return nil, err
	}
	rows, err := d.Query(query, append([]any{list}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Face{}
	for rows.Next() {
		var folder string
		var face model.Face
		if err := rows.Scan(&folder, &face.Title, &face.By, &face.Color); err != nil {
			return nil, err
		}
		out[folder] = face
	}
	return out, rows.Err()
}

// OfReleases returns the folders of the albums of each of the releases, by
// release, in one query.
func (r *Albums) OfReleases(releaseIDs []string) (map[string][]string, error) {
	ids, err := json.Marshal(releaseIDs)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query("SELECT release_id, folder FROM albums WHERE release_id <> '' AND release_id IN (SELECT value FROM json_each(?)) ORDER BY folder", string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var release, folder string
		if err := rows.Scan(&release, &folder); err != nil {
			return nil, err
		}
		out[release] = append(out[release], folder)
	}
	return out, rows.Err()
}

// Contents returns what each album holds, one line per track ("1.2
// Title"; disc 0 when the file names none), for the albums whose release
// lies in another folder too.
func (r *Albums) Contents() (map[string]string, error) {
	rows, err := r.db.Query(`SELECT folder, group_concat(disc || '.' || track || ' ' || title, char(10)) FROM
		(SELECT folder, CASE WHEN json_extract(g.tags, '$.DISCNUMBER') IS NULL THEN 0 ELSE disc END AS disc, track, title
		FROM tracks t LEFT JOIN track_tags g ON g.track_id = t.id WHERE folder IN
			(SELECT folder FROM albums WHERE release_id IN
				(SELECT release_id FROM albums WHERE release_id <> '' GROUP BY release_id HAVING count(*) > 1))
		ORDER BY folder, disc, track, title)
		GROUP BY folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]string{}
	for rows.Next() {
		var folder, content string
		if err := rows.Scan(&folder, &content); err != nil {
			return nil, err
		}
		out[folder] = content
	}
	return out, rows.Err()
}

// Broken returns the folders with files that could not be read.
func (r *Albums) Broken() ([]string, error) {
	return r.folders("SELECT folder FROM albums WHERE problems > 0")
}

// Uncovered returns the folders whose cover is not read yet: those whose
// picture failed, and after migration 0003 all.
func (r *Albums) Uncovered() ([]string, error) {
	return r.folders("SELECT folder FROM albums WHERE folder NOT IN (SELECT folder FROM covers)")
}

func (r *Albums) folders(query string, args ...any) ([]string, error) {
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		out = append(out, folder)
	}
	return out, rows.Err()
}

// Files returns what the last scan saw, per folder.
func (r *Albums) Files() (map[string][]model.File, error) {
	rows, err := r.db.Query("SELECT folder, name, size, changed FROM files ORDER BY folder, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.File{}
	for rows.Next() {
		var folder string
		var file model.File
		var changed int64
		if err := rows.Scan(&folder, &file.Name, &file.Size, &changed); err != nil {
			return nil, err
		}
		file.Changed = time.Unix(0, changed)
		out[folder] = append(out[folder], file)
	}
	return out, rows.Err()
}

// Put replaces these albums in one transaction.
func (r *Albums) Put(entries []model.Entry) error { return r.Renew(entries, nil) }

// Renew is Put that keeps, for the albums named by same, what MusicBrainz was
// found to say otherwise (Z-03): their files are as they were, and asking
// again takes a second each.
func (r *Albums) Renew(entries []model.Entry, same map[string]bool) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		run := newBatch(tx)
		for _, entry := range entries {
			if err := inheritMarks(run, entry); err != nil {
				return err
			}
			if err := renewAlbum(tx, run, entry, same[entry.Album.Folder]); err != nil {
				return err
			}
		}
		return nil
	})
}

// Drop removes the albums of folders that are gone. What only Kontor knows
// about them stays: the folder may come back.
func (r *Albums) Drop(folders []string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, folder := range folders {
			if err := dropAlbum(tx, folder); err != nil {
				return err
			}
		}
		return nil
	})
}

// Note stores what only Kontor knows, replacing what it knew before.
func (r *Albums) Note(notes []model.Note) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, note := range notes {
			if _, err := tx.Exec("INSERT OR REPLACE INTO album_notes (folder, added, source) VALUES (?, ?, ?)",
				note.Folder, note.Added.Unix(), note.Source); err != nil {
				return err
			}
			for _, name := range note.Instrumental {
				if _, err := tx.Exec("INSERT OR REPLACE INTO track_notes (folder, name, instrumental) VALUES (?, ?, 1)",
					note.Folder, name); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func dropAlbum(tx execer, folder string) error {
	_, err := tx.Exec("DELETE FROM albums WHERE folder = ?", folder)
	return err
}

func putAlbum(tx execer, entry model.Entry) error {
	a := entry.Album
	if err := dropAlbum(tx, a.Folder); err != nil {
		return err
	}
	if _, err := tx.Exec("INSERT INTO albums ("+albumCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		a.Folder, a.Artist, a.Title, a.Comment, a.Year, a.OriginalYear, a.Type, a.Label, a.Country, a.Genre,
		a.ReleaseID, a.Codec, a.Cover, a.Length.Milliseconds(), a.Tracks, a.Expected, a.Lyrics, a.Synced, a.Instrumental, a.BitDepth, a.Problems); err != nil {
		return err
	}

	if c := entry.Cover; c != nil {
		// A picture that could not be made is stored empty, so it is not read again.
		thumb := append([]byte{}, c.Thumb...)
		if _, err := tx.Exec("INSERT INTO covers (folder, color, thumb) VALUES (?, ?, ?)", a.Folder, c.Color, thumb); err != nil {
			return err
		}
	}
	if entry.Loudless {
		if _, err := tx.Exec("INSERT INTO loudless (folder) VALUES (?)", a.Folder); err != nil {
			return err
		}
	}
	for _, file := range entry.Others {
		if err := putFile(tx, a.Folder, file); err != nil {
			return err
		}
	}
	for _, track := range entry.Tracks {
		if err := putTrack(tx, a.Folder, track); err != nil {
			return err
		}
	}
	if err := putLyrics(tx, a.Folder, entry); err != nil {
		return err
	}
	if err := putArtists(tx, a.Folder, entry.Tracks); err != nil {
		return err
	}
	return putCredit(tx, a.Folder, entry.Tracks)
}

// putLyrics stores the files of lyrics, and counts the plain ones anew: a
// change may have written them.
func putLyrics(tx execer, folder string, entry model.Entry) error {
	for _, file := range entry.Lyrics {
		if _, err := tx.Exec("INSERT INTO side_lyrics (folder, name, text, clear) VALUES (?, ?, ?, ?)",
			folder, file.Name, file.Text, file.Clear); err != nil {
			return err
		}
	}
	if _, err := tx.Exec("DELETE FROM plain WHERE folder = ?", folder); err != nil {
		return err
	}
	if entry.Plain == (model.Plain{}) {
		return nil
	}
	_, err := tx.Exec("INSERT INTO plain (folder, convert, spare) VALUES (?, ?, ?)", folder, entry.Plain.Convert, entry.Plain.Spare)
	return err
}

func putFile(tx execer, folder string, file model.File) error {
	_, err := tx.Exec("INSERT INTO files (folder, name, size, changed) VALUES (?, ?, ?, ?)",
		folder, file.Name, file.Size, file.Changed.UnixNano())
	return err
}

func putTrack(tx execer, folder string, t model.TrackRow) error {
	if err := putFile(tx, folder, model.File{Name: t.Name, Size: t.Size, Changed: t.Changed}); err != nil {
		return err
	}
	if err := putMisnamed(tx, folder, t); err != nil {
		return err
	}

	res, err := tx.Exec(`INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate,
		sample_rate, bit_depth, pictures, lyrics, problem) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		folder, t.Name, t.Disc, t.Number, t.Title, t.Artist, t.Length.Milliseconds(),
		t.Audio.Codec, t.Audio.Bitrate, t.Audio.SampleRate, t.Audio.BitDepth, t.Pictures, t.Lyrics, t.Problem)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}

	tags, err := json.Marshal(t.Tags)
	if err != nil {
		return err
	}
	_, err = tx.Exec("INSERT INTO track_tags (track_id, tags) VALUES (?, ?)", id, string(tags))
	return err
}

func scanAlbum(row scanner) (model.Album, error) {
	var a model.Album
	var length int64
	err := row.Scan(&a.Folder, &a.Artist, &a.Title, &a.Comment, &a.Year, &a.OriginalYear, &a.Type, &a.Label, &a.Country, &a.Genre,
		&a.ReleaseID, &a.Codec, &a.Cover, &length, &a.Tracks, &a.Expected, &a.Lyrics, &a.Synced, &a.Instrumental, &a.BitDepth, &a.Problems)
	a.Length = time.Duration(length) * time.Millisecond
	return a, err
}
