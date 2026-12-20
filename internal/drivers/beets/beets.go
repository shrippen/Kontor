// Package beets reads the library.db of beets, for the move to Kontor. It
// opens the file read-only and never writes.
package beets

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver"

	"kontor/internal/model"
)

// errAbsolute means that beets does not store paths below the library.
var errAbsolute = errors.New("beets keeps only absolute paths here, expected them below the library")

// Album is an album as beets knows it, in one folder: an album of beets in
// two folders gives two.
type Album struct {
	Note        model.Note
	Outside     bool   // not in the library: Folder is an absolute path
	BeetsFolder string // where beets has it, if the disk has another spelling
	Artist      string
	Title       string
	Year        int
	ReleaseID   string
	Tracks      int
}

// beets keeps data_source as a flexible field, per album or per track.
// Sorted by path, the tracks of one folder come together, also those added
// to it later.
const query = `
SELECT cast(i.path AS TEXT), a.id, a.added, a.albumartist, a.album, a.year, coalesce(a.mb_albumid, ''),
       coalesce(aa.value, ia.value, ''), coalesce(ii.value, '0')
  FROM items i
  JOIN albums a ON a.id = i.album_id
  LEFT JOIN album_attributes aa ON aa.entity_id = a.id AND aa.key = 'data_source'
  LEFT JOIN item_attributes ia ON ia.entity_id = i.id AND ia.key = 'data_source'
  LEFT JOIN item_attributes ii ON ii.entity_id = i.id AND ii.key = 'lyrics_instrumental'
 ORDER BY a.id, cast(i.path AS TEXT)`

const instrumental = "1"

// Read returns all albums. file may lie on a read-only disk.
func Read(file string) ([]Album, error) {
	dsn := (&url.URL{Scheme: "file", OmitHost: true, Path: file, RawQuery: "mode=ro&immutable=1"}).String()
	d, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	defer d.Close()

	rows, err := d.Query(query)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	defer rows.Close()

	var out []Album
	lastID, lastFolder, inside := int64(-1), "", false
	for rows.Next() {
		var track, source, sung string
		var id int64
		var added float64
		var album Album
		if err := rows.Scan(&track, &id, &added, &album.Artist, &album.Title, &album.Year, &album.ReleaseID, &source, &sung); err != nil {
			return nil, err
		}
		folder := path.Dir(track)
		if id != lastID || folder != lastFolder {
			album.Outside = path.IsAbs(track)
			inside = inside || !album.Outside
			album.Note = model.Note{Folder: folder, Added: time.Unix(int64(added), 0), Source: source}
			out = append(out, album)
			lastID, lastFolder = id, folder
		}
		now := &out[len(out)-1]
		now.Tracks++
		if sung == instrumental {
			now.Note.Instrumental = append(now.Note.Instrumental, path.Base(track))
		}
	}
	if len(out) > 0 && !inside {
		return nil, errAbsolute
	}
	return out, rows.Err()
}
