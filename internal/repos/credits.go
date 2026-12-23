package repos

import (
	"kontor/internal/model"
)

// Credits returns for every album the artist and release group its first
// track names, in one query. json_extract of a one-value list is its value.
func (r *Albums) Credits() ([]model.Credit, error) {
	artist, group := "$."+model.TagAlbumArtistID, "$."+model.TagReleaseGroupID
	rows, err := r.db.Query(`SELECT a.folder, a.artist,
		CASE WHEN json_array_length(g.tags, ?1) = 1 THEN json_extract(g.tags, ?1 || '[0]') ELSE '' END,
		IFNULL(json_extract(g.tags, ?2 || '[0]'), '')
		FROM albums a
		JOIN track_tags g ON g.track_id = (SELECT id FROM tracks WHERE folder = a.folder ORDER BY disc, track LIMIT 1)
		ORDER BY a.folder`, artist, group)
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
