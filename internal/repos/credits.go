package repos

import (
	"cmp"
	"database/sql"
	"slices"

	"kontor/internal/model"
)

// Credits returns for every album the artist and release group its first
// track names, in one query.
func (r *Albums) Credits() ([]model.Credit, error) {
	rows, err := r.db.Query("SELECT folder, artist, artist_id, group_id FROM albums ORDER BY folder")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Credit
	for rows.Next() {
		var c model.Credit
		if err := rows.Scan(&c.Folder, &c.Artist, &c.ArtistID, &c.GroupID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// putCredit stores beside an album what Credits lists. Several artists count
// as none: no single page fits them.
func putCredit(tx *sql.Tx, folder string, tracks []model.TrackRow) error {
	if len(tracks) == 0 {
		return nil
	}
	first := slices.MinFunc(tracks, func(a, b model.TrackRow) int {
		return cmp.Or(cmp.Compare(a.Disc, b.Disc), cmp.Compare(a.Number, b.Number))
	})

	var artist, group string
	if ids := first.Tags[model.TagAlbumArtistID]; len(ids) == 1 {
		artist = ids[0]
	}
	if ids := first.Tags[model.TagReleaseGroupID]; len(ids) > 0 {
		group = ids[0]
	}
	_, err := tx.Exec("UPDATE albums SET artist_id = ?, group_id = ? WHERE folder = ?", artist, group, folder)
	return err
}
