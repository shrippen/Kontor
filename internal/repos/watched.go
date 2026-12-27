package repos

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"gopkg.in/yaml.v3"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Watched holds the watched artists, labels and series, their release groups and what was told.
type Watched struct{ db *sql.DB }

// NewWatched returns the store on d.
func NewWatched(d *sql.DB) *Watched { return &Watched{db: d} }

// Add starts to watch an artist; one watched already stays as it is.
func (r *Watched) Add(artist model.Watched) error {
	kinds, err := json.Marshal(artist.Kinds)
	if err != nil {
		return err
	}
	_, err = r.db.Exec("INSERT OR IGNORE INTO watched (artist_id, kind, name, since, kinds, added, mode, quality) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
		artist.ID, artist.Kind, artist.Name, artist.Since, string(kinds), artist.Added.Unix(), artist.Mode, artist.Quality)
	return err
}

// Remove stops watching an artist. Its page stays, so name and kind do.
func (r *Watched) Remove(id string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO discography_asked (artist_id, asked, name, kind) SELECT artist_id, 0, name, kind FROM watched WHERE artist_id = ?
			ON CONFLICT (artist_id) DO UPDATE SET name = excluded.name, kind = excluded.kind`, id); err != nil {
			return err
		}
		_, err := tx.Exec("DELETE FROM watched WHERE artist_id = ?", id)
		return err
	})
}

// SetProfile changes what an artist is watched for; kind, name and day of
// adding stay. A label is asked anew: its list goes back to its day only.
func (r *Watched) SetProfile(artist model.Watched) error {
	data, err := json.Marshal(artist.Kinds)
	if err != nil {
		return err
	}
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM discography_asked WHERE artist_id IN (SELECT artist_id FROM watched WHERE artist_id = ? AND kind = ? AND since > ?)",
			artist.ID, model.WatchLabel, artist.Since); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE watched SET kinds = ?, since = ?, mode = ?, quality = ? WHERE artist_id = ?",
			string(data), artist.Since, artist.Mode, artist.Quality, artist.ID)
		return err
	})
}

// All returns the watched artists by name.
func (r *Watched) All() ([]model.Watched, error) {
	rows, err := r.db.Query("SELECT artist_id, kind, name, since, kinds, added, mode, quality FROM watched ORDER BY name COLLATE NOCASE, artist_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Watched
	for rows.Next() {
		var w model.Watched
		var kinds string
		var added int64
		if err := rows.Scan(&w.ID, &w.Kind, &w.Name, &w.Since, &kinds, &added, &w.Mode, &w.Quality); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(kinds), &w.Kinds); err != nil {
			return nil, err
		}
		w.Added = time.Unix(added, 0)
		out = append(out, w)
	}
	return out, rows.Err()
}

// SetGroups replaces the release groups of an artist, as asked at that time.
func (r *Watched) SetGroups(id string, groups []model.ReleaseGroup, list model.ListState, asked time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM discography WHERE artist_id = ?", id); err != nil {
			return err
		}
		for _, g := range groups {
			secondary, err := json.Marshal(g.Secondary)
			if err != nil {
				return err
			}
			if _, err := tx.Exec("INSERT OR REPLACE INTO discography (artist_id, group_id, title, type, secondary, date, artist) VALUES (?, ?, ?, ?, ?, ?, ?)",
				id, g.ID, g.Title, g.Type, string(secondary), g.FirstDate, g.Artist); err != nil {
				return err
			}
		}
		_, err := tx.Exec("INSERT INTO discography_asked (artist_id, asked, list) VALUES (?, ?, ?) ON CONFLICT (artist_id) DO UPDATE SET asked = excluded.asked, list = excluded.list", id, asked.Unix(), list)
		return err
	})
}

// Reask has the release groups of an artist, label or series count as never
// asked for; those there stay.
func (r *Watched) Reask(id string) error {
	_, err := r.db.Exec("UPDATE discography_asked SET asked = 0 WHERE artist_id = ?", id)
	return err
}

// SetName keeps the name of an artist that was asked for, also for one
// watched with its ID in place of a name.
func (r *Watched) SetName(id, name string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("UPDATE discography_asked SET name = ? WHERE artist_id = ?", name, id); err != nil {
			return err
		}
		_, err := tx.Exec("UPDATE watched SET name = ? WHERE artist_id = ? AND name = artist_id", name, id)
		return err
	})
}

// Kept returns what is known of an artist, label or series beside its
// releases, watched or not; of an unknown ID that it is an artist. One that
// is only suggested (#285) has the name of the suggestion.
func (r *Watched) Kept(id string) (model.Kept, error) {
	out := model.Kept{Kind: model.WatchArtist}
	var asked int64
	err := r.db.QueryRow("SELECT name, kind, list, asked FROM discography_asked WHERE artist_id = ?", id).Scan(&out.Name, &out.Kind, &out.List, &asked)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if asked != 0 {
		out.Asked = time.Unix(asked, 0)
	}
	if out.Name != "" {
		return out, nil
	}
	out.Name, err = r.suggested(id)
	out.Lent = out.Name != ""
	return out, err
}

// suggested is the name a suggestion or a stored answer gives an ID, or "".
func (r *Watched) suggested(id string) (string, error) {
	var name string
	err := r.db.QueryRow(`SELECT name FROM discover_found WHERE artist_id = ?
		UNION ALL SELECT name FROM discover_similar WHERE artist_id = ? LIMIT 1`, id, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// Asked says when each artist was last asked for.
func (r *Watched) Asked() (map[string]time.Time, error) {
	rows, err := r.db.Query("SELECT artist_id, asked FROM discography_asked WHERE asked > 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]time.Time{}
	for rows.Next() {
		var id string
		var asked int64
		if err := rows.Scan(&id, &asked); err != nil {
			return nil, err
		}
		out[id] = time.Unix(asked, 0)
	}
	return out, rows.Err()
}

// Whole says of which artists MusicBrainz' list came in full.
func (r *Watched) Whole() (map[string]bool, error) {
	rows, err := r.db.Query("SELECT artist_id FROM discography_asked WHERE asked > 0 AND list = ?", model.ListWhole)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Recent returns by artist the release groups of the watched artists that
// may be dated since their day. It only spares reading the old ones; what
// counts, checks.News decides.
func (r *Watched) Recent() (map[string][]model.ReleaseGroup, error) {
	// CROSS JOIN fixes SQLite's order: watched first, then each list by its
	// key, not a look into watched per row. 12 instead of 22 ms on 50,000 rows.
	return r.groups(`SELECT d.artist_id, group_id, title, type, secondary, date, artist FROM watched w
		CROSS JOIN discography d ON d.artist_id = w.artist_id WHERE d.date >= substr(w.since, 1, length(d.date))`)
}

// Undated returns by artist the release groups without a date that the
// library lacks and the owner did not hide, unless another watched one has a
// date for them.
func (r *Watched) Undated() (map[string][]model.ReleaseGroup, error) {
	return r.groups(`SELECT d.artist_id, group_id, title, type, secondary, date, artist FROM discography d
		JOIN watched w ON w.artist_id = d.artist_id WHERE d.date = ''
		AND group_id NOT IN (SELECT group_id FROM albums)
		AND group_id NOT IN (SELECT group_id FROM news_seen WHERE state = ?)
		AND group_id NOT IN (SELECT k.group_id FROM discography k JOIN watched kw ON kw.artist_id = k.artist_id WHERE k.date <> '')`, model.NewsHidden)
}

// Dates returns by release group what the lists of the watched ones say of its
// date, where the lists differ, e.g. "" of an artist and "2026" of a label.
// Every row is still read, as no index has the groups; only those asked for are
// sorted and compared.
func (r *Watched) Dates(groups []string) (map[string][]string, error) {
	ids, err := json.Marshal(groups)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`WITH asked AS MATERIALIZED (SELECT artist_id, group_id, date FROM discography
			WHERE group_id IN (SELECT value FROM json_each(?)))
		SELECT DISTINCT group_id, date FROM asked JOIN watched USING (artist_id) WHERE date <> ''
		AND group_id IN (SELECT group_id FROM asked GROUP BY group_id HAVING min(date) <> max(date))`, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]string{}
	for rows.Next() {
		var id, date string
		if err := rows.Scan(&id, &date); err != nil {
			return nil, err
		}
		out[id] = append(out[id], date)
	}
	return out, rows.Err()
}

// StudioAlbums returns by artist of the library the release groups that are
// albums without a further kind, have a date and are in no album of it.
func (r *Watched) StudioAlbums() (map[string][]model.ReleaseGroup, error) {
	return r.groups(`SELECT artist_id, group_id, title, type, secondary, date, artist FROM discography
		WHERE type = ? AND secondary IN ('[]', 'null') AND date <> ''
		AND artist_id IN (SELECT artist_id FROM albums)
		AND group_id NOT IN (SELECT group_id FROM albums)`, model.KindAlbum)
}

// GroupsOf returns the release groups of one artist.
func (r *Watched) GroupsOf(id string) ([]model.ReleaseGroup, error) {
	found, err := r.groups("SELECT artist_id, group_id, title, type, secondary, date, artist FROM discography WHERE artist_id = ?", id)
	return found[id], err
}

func (r *Watched) groups(query string, args ...any) (map[string][]model.ReleaseGroup, error) {
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string][]model.ReleaseGroup{}
	for rows.Next() {
		var owner, secondary string
		var g model.ReleaseGroup
		if err := rows.Scan(&owner, &g.ID, &g.Title, &g.Type, &secondary, &g.FirstDate, &g.Artist); err != nil {
			return nil, err
		}
		if secondary != "[]" && secondary != "null" { // most have none
			if err := json.Unmarshal([]byte(secondary), &g.Secondary); err != nil {
				return nil, err
			}
		}
		out[owner] = append(out[owner], g)
	}
	return out, rows.Err()
}

// Seen returns what became of the new releases, by release group.
func (r *Watched) Seen() (map[string]model.NewsState, error) {
	rows, err := r.db.Query("SELECT group_id, state FROM news_seen")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.NewsState{}
	for rows.Next() {
		var id string
		var state model.NewsState
		if err := rows.Scan(&id, &state); err != nil {
			return nil, err
		}
		out[id] = state
	}
	return out, rows.Err()
}

// SetSeen keeps what became of releases. A hidden one stays hidden.
func (r *Watched) SetSeen(ids []string, state model.NewsState, at time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, id := range ids {
			if _, err := tx.Exec(`INSERT INTO news_seen (group_id, state, at) VALUES (?, ?, ?)
				ON CONFLICT (group_id) DO UPDATE SET state = excluded.state, at = excluded.at WHERE state <> ?`,
				id, state, at.Unix(), model.NewsHidden); err != nil {
				return err
			}
		}
		return nil
	})
}

// Fetched returns the releases handed to the downloads, by release group.
func (r *Watched) Fetched() (map[string]model.Handed, error) {
	rows, err := r.db.Query("SELECT n.group_id, n.download, n.at, ifnull(d.state, ''), ifnull(d.ended, 0), ifnull(d.quality, ''), ifnull(d.note, '') FROM news_fetched n LEFT JOIN downloads d ON d.id = n.download")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Handed{}
	for rows.Next() {
		var id, text string
		var h model.Handed
		var at, ended int64
		if err := rows.Scan(&id, &h.Download, &at, &h.State, &ended, &h.Quality, &text); err != nil {
			return nil, err
		}
		var note model.DownloadNote
		if err := yaml.Unmarshal([]byte(text), &note); err != nil {
			return nil, err
		}
		h.At, h.Ended = time.Unix(at, 0), fromNanos(ended)
		h.Have = slices.ContainsFunc(note.Reasons, func(f model.Flaw) bool { return f.Kind == model.FlawHave })
		out[id] = h
	}
	return out, rows.Err()
}

// SetFetched keeps which download a release was handed to.
func (r *Watched) SetFetched(groupID string, download int64, at time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO news_fetched (group_id, download, at) VALUES (?, ?, ?)", groupID, download, at.Unix())
	return err
}

// AddHit keeps a hit to be told; one known already stays as it is.
func (r *Watched) AddHit(hit model.Hit) error {
	_, err := r.db.Exec("INSERT OR IGNORE INTO hits (folder, release_id, artist, title) VALUES (?, ?, ?, ?)",
		hit.Folder, hit.ReleaseID, hit.Artist, hit.Title)
	return err
}

// UntoldHits returns the hits no message named yet, by folder.
func (r *Watched) UntoldHits() ([]model.Hit, error) {
	rows, err := r.db.Query("SELECT folder, release_id, artist, title FROM hits WHERE told = 0 ORDER BY folder, release_id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.Hit
	for rows.Next() {
		var h model.Hit
		if err := rows.Scan(&h.Folder, &h.ReleaseID, &h.Artist, &h.Title); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// SetHitsTold marks hits as told.
func (r *Watched) SetHitsTold(hits []model.Hit, at time.Time) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for _, h := range hits {
			if _, err := tx.Exec("UPDATE hits SET told = ? WHERE folder = ? AND release_id = ?", at.Unix(), h.Folder, h.ReleaseID); err != nil {
				return err
			}
		}
		return nil
	})
}
