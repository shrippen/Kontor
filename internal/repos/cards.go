package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"kontor/internal/model"
)

// ErrNoAlbum means the catalogue has no album in that folder.
var ErrNoAlbum = model.NotFound("no such album")

// Cards returns every album as lists show it.
func (r *Albums) Cards() ([]model.Card, error) {
	// Instrumental: what the lyrics say, and the marked tracks that have none.
	rows, err := r.db.Query(`SELECT a.folder, a.artist, a.title, a.year, a.tracks, a.expected, a.problems,
		a.lyrics, a.codec, a.cover, coalesce(c.color, ''), coalesce(n.added, 0), a.synced, a.bit_depth,
		a.instrumental + coalesce(i.marked, 0), a.release_id, a.genre, a.length_ms
		FROM albums a LEFT JOIN covers c USING (folder) LEFT JOIN album_notes n USING (folder)
		LEFT JOIN (SELECT folder, count(*) AS marked FROM track_notes JOIN tracks USING (folder, name)
			WHERE instrumental = 1 AND tracks.lyrics = ? GROUP BY folder) i USING (folder)`, model.LyricsNone)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Card
	for rows.Next() {
		var c model.Card
		var added, length int64
		if err := rows.Scan(&c.Folder, &c.Artist, &c.Title, &c.Year, &c.Tracks, &c.Expected, &c.Problems,
			&c.Lyrics, &c.Codec, &c.Cover, &c.Color, &added, &c.Synced, &c.BitDepth, &c.Instrumental, &c.ReleaseID,
			&c.Genre, &length); err != nil {
			return nil, err
		}
		c.Length = time.Duration(length) * time.Millisecond
		if added > 0 {
			c.Added = time.Unix(added, 0)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Thumb returns the small cover of an album; empty if there is none.
func (r *Albums) Thumb(folder string) ([]byte, error) {
	var thumb []byte
	err := r.db.QueryRow("SELECT thumb FROM covers WHERE folder = ?", folder).Scan(&thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return thumb, err
}

// Entry returns an album with its tracks, their tags and its other files.
func (r *Albums) Entry(folder string) (model.Entry, error) {
	album, err := r.Get(folder)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Entry{}, ErrNoAlbum
	}
	if err != nil {
		return model.Entry{}, err
	}

	entry := model.Entry{Album: album}
	if entry.Tracks, err = r.tracks(folder); err != nil {
		return entry, err
	}
	if entry.Others, err = r.others(folder); err != nil {
		return entry, err
	}
	entry.Lyrics, err = r.sideLyrics(folder)
	return entry, err
}

// Track returns the track in a folder whose file has this name; ErrNoAlbum
// when the catalogue has none.
func (r *Albums) Track(folder, name string) (model.TrackRow, error) {
	tracks, err := r.tracks(folder)
	if err != nil {
		return model.TrackRow{}, err
	}
	at := slices.IndexFunc(tracks, func(t model.TrackRow) bool { return t.Name == name })
	if at < 0 {
		return model.TrackRow{}, ErrNoAlbum
	}
	return tracks[at], nil
}

// Sound sums up the sound of an album from its tracks' audio alone, without
// their tags; ErrNoAlbum if there is none (E-10).
func (r *Albums) Sound(folder string) (model.Sound, error) {
	album, err := r.Get(folder)
	if errors.Is(err, sql.ErrNoRows) {
		return model.Sound{}, ErrNoAlbum
	}
	if err != nil {
		return model.Sound{}, err
	}

	rows, err := r.db.Query(`SELECT length_ms, codec, bitrate, sample_rate, bit_depth, problem FROM tracks WHERE folder = ?`, folder)
	if err != nil {
		return model.Sound{}, err
	}
	defer rows.Close()

	var tracks []model.Track
	for rows.Next() {
		var t model.Track
		var length int64
		if err := rows.Scan(&length, &t.Audio.Codec, &t.Audio.Bitrate, &t.Audio.SampleRate, &t.Audio.BitDepth, &t.Problem); err != nil {
			return model.Sound{}, err
		}
		t.Length = time.Duration(length) * time.Millisecond
		tracks = append(tracks, t)
	}
	return model.SoundOf(tracks, album.Expected), rows.Err()
}

// Sounds is Sound for many albums in two queries; a folder with no album
// is missing from the result.
func (r *Albums) Sounds(folders []string) (map[string]model.Sound, error) {
	names, err := json.Marshal(folders)
	if err != nil {
		return nil, err
	}
	expected, err := r.expected(string(names))
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`SELECT folder, length_ms, codec, bitrate, sample_rate, bit_depth, problem FROM tracks
		WHERE folder IN (SELECT value FROM json_each(?)) ORDER BY folder`, string(names))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	// One folder after the other, all in the same slice: a slice of its own for
	// each of hundreds of albums is much to throw away for a page.
	out := make(map[string]model.Sound, len(expected))
	var tracks []model.Track
	last := ""
	for rows.Next() {
		var folder string
		var t model.Track
		var length int64
		if err := rows.Scan(&folder, &length, &t.Audio.Codec, &t.Audio.Bitrate, &t.Audio.SampleRate, &t.Audio.BitDepth, &t.Problem); err != nil {
			return nil, err
		}
		t.Length = time.Duration(length) * time.Millisecond
		if folder != last {
			out[last] = model.SoundOf(tracks, expected[last])
			tracks, last = tracks[:0], folder
		}
		tracks = append(tracks, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out[last] = model.SoundOf(tracks, expected[last])
	delete(out, "") // of the start, before the first folder

	// An album without tracks has a sound too.
	for folder, n := range expected {
		if _, ok := out[folder]; !ok {
			out[folder] = model.SoundOf(nil, n)
		}
	}
	return out, nil
}

// expected returns the expected track count of each album named in the
// JSON list of folders.
func (r *Albums) expected(names string) (map[string]int, error) {
	rows, err := r.db.Query("SELECT folder, expected FROM albums WHERE folder IN (SELECT value FROM json_each(?))", names)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var folder string
		var n int
		if err := rows.Scan(&folder, &n); err != nil {
			return nil, err
		}
		out[folder] = n
	}
	return out, rows.Err()
}

func (r *Albums) tracks(folder string) ([]model.TrackRow, error) {
	rows, err := r.db.Query(`SELECT t.name, t.disc, t.track, t.title, t.artist, t.length_ms, t.codec, t.bitrate,
		t.sample_rate, t.bit_depth, t.pictures, t.lyrics, t.problem, coalesce(f.size, 0), coalesce(f.changed, 0), coalesce(g.tags, '{}')
		FROM tracks t LEFT JOIN track_tags g ON g.track_id = t.id
		LEFT JOIN files f ON f.folder = t.folder AND f.name = t.name
		WHERE t.folder = ? ORDER BY t.disc, t.track, t.name`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.TrackRow
	for rows.Next() {
		var t model.TrackRow
		var length, changed int64
		var tags string
		if err := rows.Scan(&t.Name, &t.Disc, &t.Number, &t.Title, &t.Artist, &length, &t.Audio.Codec, &t.Audio.Bitrate,
			&t.Audio.SampleRate, &t.Audio.BitDepth, &t.Pictures, &t.Lyrics, &t.Problem, &t.Size, &changed, &tags); err != nil {
			return nil, err
		}
		t.Length, t.Changed = time.Duration(length)*time.Millisecond, time.Unix(0, changed)
		if err := json.Unmarshal([]byte(tags), &t.Tags); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (r *Albums) others(folder string) ([]model.File, error) {
	rows, err := r.db.Query(`SELECT name, size, changed FROM files
		WHERE folder = ?1 AND name NOT IN (SELECT name FROM tracks WHERE folder = ?1) ORDER BY name`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.File
	for rows.Next() {
		var f model.File
		var changed int64
		if err := rows.Scan(&f.Name, &f.Size, &changed); err != nil {
			return nil, err
		}
		f.Changed = time.Unix(0, changed)
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *Albums) sideLyrics(folder string) ([]model.LyricFile, error) {
	rows, err := r.db.Query("SELECT name, text, clear FROM side_lyrics WHERE folder = ? ORDER BY name", folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.LyricFile
	for rows.Next() {
		var f model.LyricFile
		if err := rows.Scan(&f.Name, &f.Text, &f.Clear); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
