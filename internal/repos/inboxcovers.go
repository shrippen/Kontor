package repos

import (
	"database/sql"
	"errors"
	"time"

	"kontor/internal/model"
)

// KeptCover is what is kept about the cover of an inbox folder, without the
// picture.
type KeptCover struct {
	Unit  model.Found // Folder, Changed, Files and Bytes when it was read
	Color string      // "" if it has no picture
	Sum   string      // of the small picture
	Kind  CoverKept
}

// CoverKept says whether a kept cover is the last word on a folder.
type CoverKept int

const (
	CoverRead CoverKept = iota
	// CoverStandIn is shown for a better one that could not be read.
	CoverStandIn
)

// SetCover keeps the small cover of an inbox folder as it holds unit; the
// zero Cover for one without a picture.
func (r *Matches) SetCover(unit model.Found, cover model.Cover, kind CoverKept) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO inbox_covers (folder, changed, files, bytes, color, sum, thumb, stand_in) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		unit.Folder, unit.Changed.UnixNano(), unit.Files, unit.Bytes, cover.Color, model.ContentSum(string(cover.Thumb)), cover.Thumb, kind)
	return err
}

// Covers says of which inbox folders a cover was read, by folder.
func (r *Matches) Covers() (map[string]KeptCover, error) {
	return keyed(r.db, "SELECT folder, changed, files, bytes, color, sum, stand_in FROM inbox_covers",
		nil, func(row scanner) (string, KeptCover, error) {
			var k KeptCover
			var changed int64
			if err := row.Scan(&k.Unit.Folder, &changed, &k.Unit.Files, &k.Unit.Bytes, &k.Color, &k.Sum, &k.Kind); err != nil {
				return k.Unit.Folder, k, err
			}
			k.Unit.Changed = time.Unix(0, changed)
			return k.Unit.Folder, k, nil
		})
}

// Cover is the small picture of an inbox folder; empty if it has none.
func (r *Matches) Cover(folder string) (thumb []byte, err error) {
	err = r.db.QueryRow("SELECT thumb FROM inbox_covers WHERE folder = ?", folder).Scan(&thumb)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return thumb, err
}

// CoverOf is the colour and sum of the small picture of an inbox folder; "" if
// it has none.
func (r *Matches) CoverOf(folder string) (color, sum string, err error) {
	err = r.db.QueryRow("SELECT color, sum FROM inbox_covers WHERE folder = ?", folder).Scan(&color, &sum)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return color, sum, err
}

// DropCovers forgets the covers of folders that left the inbox.
func (r *Matches) DropCovers(folders []string) error {
	for _, folder := range folders {
		if _, err := r.db.Exec("DELETE FROM inbox_covers WHERE folder = ?", folder); err != nil {
			return err
		}
	}
	return nil
}
