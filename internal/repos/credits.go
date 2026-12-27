package repos

import (
	"cmp"
	"encoding/json"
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

// Credited returns how the release of each album names its artist, by
// folder and each name once (tracks may differ), where the tags say: with English names (artist_language) that is
// the original one, e.g. "久石譲" for an album of "Joe Hisaishi".
func (r *Albums) Credited() (map[string][]string, error) {
	rows, err := r.db.Query(`SELECT DISTINCT t.folder, json_extract(g.tags, '$.' || ? || '[0]') AS credit
		FROM tracks t JOIN track_tags g ON g.track_id = t.id WHERE credit <> ''`, model.TagAlbumArtistCredit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var folder, name string
		if err := rows.Scan(&folder, &name); err != nil {
			return nil, err
		}
		out[folder] = append(out[folder], name)
	}
	return out, rows.Err()
}

// AlbumArtists returns every MusicBrainz ID and name the files give as an
// artist of an album: of a shared album the pair ("Ann & Bo") and each of both.
// One track speaks for its album: reading all of a large library takes a second.
func (r *Albums) AlbumArtists() (ids, names []string, err error) {
	keys, err := json.Marshal([]string{model.TagAlbumArtist, model.TagAlbumArtists, model.TagAlbumArtistCredit, model.TagAlbumArtistID})
	if err != nil {
		return nil, nil, err
	}
	rows, err := r.db.Query(`SELECT DISTINCT k.value = ?, v.value
		FROM (SELECT min(id) AS id FROM tracks GROUP BY folder) t JOIN track_tags g ON g.track_id = t.id,
			json_each(?) k, json_each(g.tags, '$.' || k.value) v`, model.TagAlbumArtistID, string(keys))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var isID bool
		var value string
		if err := rows.Scan(&isID, &value); err != nil {
			return nil, nil, err
		}
		if isID {
			ids = append(ids, value)
			continue
		}
		names = append(names, value)
	}
	return ids, names, rows.Err()
}

// putCredit stores beside an album what Credits lists. Several artists count
// as none: no single page fits them.
func putCredit(tx execer, folder string, tracks []model.TrackRow) error {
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
