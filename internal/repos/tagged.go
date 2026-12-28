package repos

import (
	"encoding/json"

	"kontor/internal/model"
)

// Tagged reads name, problem and tags of the tracks of the albums in folders,
// of all albums for nil: album by album, the tracks in their order. One query,
// for what is done to thousands of albums.
func (r *Albums) Tagged(folders []string, visit func(folder string, track model.TrackRow)) error {
	query := `SELECT t.folder, t.name, t.problem, coalesce(g.tags, '{}')
		FROM tracks t LEFT JOIN track_tags g ON g.track_id = t.id`
	var args []any
	if folders != nil {
		list, err := hexNames(folders)
		if err != nil {
			return err
		}
		query, args = query+" WHERE t.folder IN ("+namesAsked+")", []any{list}
	}

	return eachRow(r.db, query+" ORDER BY t.folder, t.disc, t.track, t.name", args, func(row scanner) error {
		var folder, tags string
		var track model.TrackRow
		if err := row.Scan(&folder, &track.Name, &track.Problem, &tags); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(tags), &track.Tags); err != nil {
			return err
		}
		visit(folder, track)
		return nil
	})
}
