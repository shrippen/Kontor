package repos

import (
	"database/sql"
	"encoding/binary"
	"path"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// samePrint joins a print with the file it was made of.
const samePrint = "f.folder = p.folder AND f.name = p.name AND f.size = p.size AND f.changed = p.changed"

// Unprinted returns the audio files without a print of them as they are now
// (Z-06), by folder, and forgets the prints of files that are gone.
func (r *Albums) Unprinted() ([]model.AlbumFile, error) {
	var out []model.AlbumFile
	err := db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM prints AS p WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + samePrint + ")"); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT f.folder, f.name, f.size, f.changed FROM tracks t
			JOIN files f ON f.folder = t.folder AND f.name = t.name
			WHERE NOT EXISTS (SELECT 1 FROM prints p WHERE ` + samePrint + `) ORDER BY f.folder, f.name`)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var file model.AlbumFile
			var changed int64
			if err := rows.Scan(&file.Folder, &file.Name, &file.Size, &changed); err != nil {
				return err
			}
			file.Changed = time.Unix(0, changed)
			out = append(out, file)
		}
		return rows.Err()
	})
	return out, err
}

// SetPrint keeps the print of a file.
func (r *Albums) SetPrint(file model.AlbumFile, length time.Duration, items []uint32) error {
	data := make([]byte, 0, 4*len(items))
	for _, item := range items {
		data = binary.LittleEndian.AppendUint32(data, item)
	}
	_, err := r.db.Exec("INSERT OR REPLACE INTO prints (folder, name, size, changed, length_ms, items) VALUES (?, ?, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), length.Milliseconds(), data)
	return err
}

// CarryPrint lets what was taken of the sound of a file, its print and the
// measure of its highs, hold on after a change that left the sound as it was:
// was is the file the change took out of this place. What was taken of another
// file than that one stays as it is, and is taken anew.
func (r *Changes) CarryPrint(rel string, was model.File) error {
	for _, table := range []string{"prints", "cutoffs"} {
		if _, err := r.db.Exec("UPDATE "+table+" AS s SET size = f.size, changed = f.changed FROM files f WHERE f.folder = s.folder AND f.name = s.name"+
			" AND s.folder = ? AND s.name = ? AND s.size = ? AND s.changed = ?",
			path.Dir(rel), path.Base(rel), was.Size, was.Changed.UnixNano()); err != nil {
			return err
		}
	}
	return nil
}

// EachPrint hands over the prints of the files that are still the same, one by
// one and the shortest first, so that they need not all be in memory.
func (r *Albums) EachPrint(take func(model.Print)) error {
	rows, err := r.db.Query("SELECT p.folder, p.name, p.length_ms, p.items FROM prints p JOIN files f ON " + samePrint +
		" WHERE length(p.items) > 0 ORDER BY p.length_ms")
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var p model.Print
		var ms int64
		var data []byte
		if err := rows.Scan(&p.Folder, &p.Name, &ms, &data); err != nil {
			return err
		}
		p.Length = time.Duration(ms) * time.Millisecond
		p.Items = make([]uint32, len(data)/4)
		for i := range p.Items {
			p.Items[i] = binary.LittleEndian.Uint32(data[4*i:])
		}
		take(p)
	}
	return rows.Err()
}

// Printed counts the audio files with a print of them as they are now, and all.
func (r *Albums) Printed() (done, all int, err error) {
	err = r.db.QueryRow("SELECT (SELECT COUNT(*) FROM prints p JOIN files f ON "+samePrint+"), (SELECT COUNT(*) FROM tracks)").Scan(&done, &all)
	return done, all, err
}

// SetDoubles replaces the groups of files that sound the same.
func (r *Albums) SetDoubles(groups []model.DoubleGroup) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM doubles"); err != nil {
			return err
		}
		run := newBatch(tx)
		for n, group := range groups {
			for _, t := range group.Tracks {
				if _, err := run.Exec("INSERT INTO doubles (grp, key, folder, name) VALUES (?, ?, ?, ?)", n, group.Key, t.Folder, t.Name); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// groupsOf are the groups of a list that still have two files.
func groupsOf(list model.DoubleList) string {
	hidden := "NOT IN"
	if list == model.HiddenDoubles {
		hidden = "IN"
	}
	return `SELECT d.grp FROM doubles d JOIN tracks t ON t.folder = d.folder AND t.name = d.name
	WHERE d.key ` + hidden + ` (SELECT key FROM doubles_hidden) GROUP BY d.grp HAVING COUNT(*) > 1`
}

// CountDoubles is how many groups a list has.
func (r *Albums) CountDoubles(list model.DoubleList) (int, error) {
	var total int
	err := r.db.QueryRow("SELECT COUNT(*) FROM (" + groupsOf(list) + ")").Scan(&total)
	return total, err
}

// Doubles returns a page of the groups of a list and how many there are.
func (r *Albums) Doubles(list model.DoubleList, offset, limit int) ([]model.DoubleGroup, int, error) {
	total, err := r.CountDoubles(list)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.db.Query(`SELECT d.grp, d.key, d.folder, d.name, t.artist, t.title, a.title, a.artist, a.type, t.codec, t.bitrate, t.length_ms
		FROM doubles d JOIN tracks t ON t.folder = d.folder AND t.name = d.name JOIN albums a ON a.folder = d.folder
		WHERE d.grp IN (`+groupsOf(list)+` ORDER BY d.grp LIMIT ? OFFSET ?) ORDER BY d.grp, d.folder, d.name`, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var out []model.DoubleGroup
	last := -1
	for rows.Next() {
		var grp int
		var key string
		var t model.DoubleTrack
		var ms int64
		if err := rows.Scan(&grp, &key, &t.Folder, &t.Name, &t.Artist, &t.Title, &t.Album, &t.AlbumArtist, &t.Type, &t.Codec, &t.Bitrate, &ms); err != nil {
			return nil, 0, err
		}
		t.Length = time.Duration(ms) * time.Millisecond
		if grp != last {
			out, last = append(out, model.DoubleGroup{Key: key}), grp
		}
		out[len(out)-1].Tracks = append(out[len(out)-1].Tracks, t)
	}
	return out, total, rows.Err()
}

// HideDouble keeps a group off the page for good.
func (r *Albums) HideDouble(key string) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO doubles_hidden (key) VALUES (?)", key)
	return err
}

// ShowDouble puts a hidden group back on the page.
func (r *Albums) ShowDouble(key string) error {
	_, err := r.db.Exec("DELETE FROM doubles_hidden WHERE key = ?", key)
	return err
}

// Songs returns every audio file of the library, by folder and name, with
// whether there is a print of it as it is now.
func (r *Albums) Songs() ([]model.SongFile, error) {
	rows, err := r.db.Query(`SELECT t.folder, t.name, t.codec, t.bitrate, t.sample_rate, t.bit_depth, t.length_ms, t.lyrics, t.problem,
		f.size, f.changed, EXISTS (SELECT 1 FROM prints p WHERE ` + samePrint + ` AND length(p.items) > 0)
		FROM tracks t JOIN files f ON f.folder = t.folder AND f.name = t.name ORDER BY t.folder, t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.SongFile
	for rows.Next() {
		var s model.SongFile
		var ms, changed int64
		if err := rows.Scan(&s.Folder, &s.Name, &s.Codec, &s.Bitrate, &s.SampleRate, &s.BitDepth, &ms, &s.Lyrics, &s.Problem,
			&s.Size, &changed, &s.Printed); err != nil {
			return nil, err
		}
		s.Length, s.Changed = time.Duration(ms)*time.Millisecond, time.Unix(0, changed)
		out = append(out, s)
	}
	return out, rows.Err()
}
