package repos

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"kontor/internal/model"
)

// sameHeard joins an answer with the file it was asked about.
const sameHeard = "f.folder = h.folder AND f.name = h.name AND f.size = h.size AND f.changed = h.changed"

// dueHeard picks the files never asked about, answered before the first time
// or failed before the second.
const dueHeard = "(h.asked IS NULL OR h.asked < CASE h.failed WHEN 0 THEN ? ELSE ? END)"

// Due are the times before which an answer and a failure are old.
type Due struct{ Answered, Failed time.Time }

// DueSound returns at most limit albums with a file that is due: those without
// a failed file first, the longest waiting of them first. It forgets the answers of
// files that are gone or changed (#290).
func (r *Albums) DueSound(due Due, limit int) ([]string, error) {
	if _, err := r.db.Exec("DELETE FROM heard AS h WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + sameHeard + ")"); err != nil {
		return nil, err
	}
	rows, err := r.db.Query(`SELECT t.folder FROM tracks t LEFT JOIN heard h ON h.folder = t.folder AND h.name = t.name
		WHERE t.problem = '' AND `+dueHeard+`
		GROUP BY t.folder ORDER BY EXISTS (SELECT 1 FROM heard x WHERE x.folder = t.folder AND x.failed = 1), MIN(ifnull(h.asked, 0)), t.folder LIMIT ?`,
		due.Answered.Unix(), due.Failed.Unix(), limit)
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

// SoundAsked counts the albums with an answer since then, and all that were
// tried.
func (r *Albums) SoundAsked(since time.Time) (answered, tried int, err error) {
	err = r.db.QueryRow("SELECT COUNT(DISTINCT CASE failed WHEN 0 THEN folder END), COUNT(DISTINCT folder) FROM heard WHERE asked >= ?",
		since.Unix()).Scan(&answered, &tried)
	return answered, tried, err
}

// UnheardTracks are the files of an album that are due, with what their tags
// say; those that failed last, or they would keep the others waiting.
func (r *Albums) UnheardTracks(folder string, due Due) ([]model.TaggedSound, error) {
	rows, err := r.db.Query(`SELECT f.name, f.size, f.changed, t.artist, t.title, g.tags FROM tracks t
		JOIN files f ON f.folder = t.folder AND f.name = t.name JOIN track_tags g ON g.track_id = t.id
		LEFT JOIN heard h ON h.folder = f.folder AND h.name = f.name AND h.size = f.size AND h.changed = f.changed
		WHERE t.folder = ? AND t.problem = '' AND `+dueHeard+` ORDER BY ifnull(h.failed, 0), ifnull(h.asked, 0), t.disc, t.track, t.name`,
		folder, due.Answered.Unix(), due.Failed.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.TaggedSound
	for rows.Next() {
		one := model.TaggedSound{AlbumFile: model.AlbumFile{Folder: folder}}
		var changed int64
		var raw []byte
		if err := rows.Scan(&one.Name, &one.Size, &changed, &one.Artist, &one.Title, &raw); err != nil {
			return nil, err
		}
		var tags model.Tags
		if err := json.Unmarshal(raw, &tags); err != nil {
			return nil, err
		}
		if ids := tags[model.TagRecordingID]; len(ids) > 0 {
			one.RecordingID = ids[0]
		}
		if albums := tags[model.TagAlbum]; len(albums) > 0 {
			one.Album = albums[0]
		}
		one.ReleaseType = tags[model.TagReleaseType]
		one.Changed = time.Unix(0, changed)
		out = append(out, one)
	}
	return out, rows.Err()
}

// SetHeard keeps the answer for a file; other is what speaks against its tags,
// the zero value if nothing does.
func (r *Albums) SetHeard(file model.AlbumFile, other model.SoundRecording, off model.SoundOff, asked time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO heard (folder, name, size, changed, asked, failed, recording, artist, title, off) VALUES (?, ?, ?, ?, ?, 0, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), asked.Unix(), other.ID, strings.Join(other.Artists, ", "), other.Title, off)
	return err
}

// SetUnheard notes that a file could not be asked about.
func (r *Albums) SetUnheard(file model.AlbumFile, tried time.Time) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO heard (folder, name, size, changed, asked, failed, recording, artist, title, off) VALUES (?, ?, ?, ?, ?, 1, '', '', '', '')",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), tried.Unix())
	return err
}

// misheard reads the tracks heard as something else, by folder, and whether
// each folder is hidden as it is heard now.
const misheard = `SELECT h.folder, t.disc, t.track, t.artist, t.title, h.recording, h.artist, h.title, h.off, ifnull(x.heard, '')
	FROM heard h JOIN files f ON ` + sameHeard + ` JOIN tracks t ON t.folder = h.folder AND t.name = h.name
	LEFT JOIN heard_hidden x ON x.folder = h.folder WHERE h.title <> ''`

// Misheard returns the tracks heard as something else of the albums that are
// not hidden, by folder, and how many albums are.
func (r *Albums) Misheard() (map[string][]model.Misheard, int, error) {
	out, stamps, err := r.misheardOf(misheard)
	if err != nil {
		return nil, 0, err
	}
	hidden := 0
	for folder, stamp := range stamps {
		if stamp == heardStamp(out[folder]) {
			delete(out, folder)
			hidden++
		}
	}
	return out, hidden, nil
}

// misheardOf reads what the query picks, and the stamps of those ever hidden.
func (r *Albums) misheardOf(query string, args ...any) (map[string][]model.Misheard, map[string]string, error) {
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	out, stamps := map[string][]model.Misheard{}, map[string]string{}
	for rows.Next() {
		var one model.Misheard
		var artist, stamp string
		if err := rows.Scan(&one.Folder, &one.Disc, &one.Number, &one.Artist, &one.Title, &one.Heard.ID, &artist, &one.Heard.Title, &one.Off, &stamp); err != nil {
			return nil, nil, err
		}
		if artist != "" {
			one.Heard.Artists = []string{artist}
		}
		out[one.Folder] = append(out[one.Folder], one)
		if stamp != "" {
			stamps[one.Folder] = stamp
		}
	}
	for _, tracks := range out {
		slices.SortFunc(tracks, inOrder)
	}
	return out, stamps, rows.Err()
}

func inOrder(a, b model.Misheard) int {
	if a.Disc != b.Disc {
		return a.Disc - b.Disc
	}
	return a.Number - b.Number
}

// heardStamp stands for what is heard in a folder, whatever its files are named.
func heardStamp(tracks []model.Misheard) string {
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.Heard.ID
	}
	slices.Sort(ids)
	return strings.Join(ids, "\n")
}

// HideHeard keeps an album off the list while the same is heard in it.
func (r *Albums) HideHeard(folder string) error {
	found, _, err := r.misheardOf(misheard+" AND h.folder = ?", folder)
	if err != nil || len(found[folder]) == 0 {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO heard_hidden (folder, heard) VALUES (?, ?)", folder, heardStamp(found[folder]))
	return err
}

// ShowHeard brings all hidden albums back.
func (r *Albums) ShowHeard() error {
	_, err := r.db.Exec("DELETE FROM heard_hidden")
	return err
}
