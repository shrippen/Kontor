package repos

import (
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
)

// sameCut joins a measure with the file it was made of.
const sameCut = "f.folder = c.folder AND f.name = c.name AND f.size = c.size AND f.changed = c.changed"

// Uncut returns the audio files without a measure of where their highs stop as
// they are now (Z-10), by folder, with codec and rate and the length, and
// forgets the measures of files that are gone.
func (r *Albums) Uncut() ([]model.SongFile, error) {
	var out []model.SongFile
	err := db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM cutoffs AS c WHERE NOT EXISTS (SELECT 1 FROM files f WHERE " + sameCut + ")"); err != nil {
			return err
		}
		rows, err := tx.Query(`SELECT f.folder, f.name, f.size, f.changed, t.codec, t.sample_rate, t.length_ms FROM tracks t
			JOIN files f ON f.folder = t.folder AND f.name = t.name
			WHERE NOT EXISTS (SELECT 1 FROM cutoffs c WHERE ` + sameCut + `) ORDER BY f.folder, f.name`)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var s model.SongFile
			var changed, ms int64
			if err := rows.Scan(&s.Folder, &s.Name, &s.Size, &changed, &s.Codec, &s.SampleRate, &ms); err != nil {
				return err
			}
			s.Length, s.Changed = time.Duration(ms)*time.Millisecond, time.Unix(0, changed)
			out = append(out, s)
		}
		return rows.Err()
	})
	return out, err
}

// SetCutoff keeps the measure of a file.
func (r *Albums) SetCutoff(file model.AlbumFile, found model.Cutoff) error {
	_, err := r.db.Exec("INSERT OR REPLACE INTO cutoffs (folder, name, size, changed, hz, drop_db, rest_db) VALUES (?, ?, ?, ?, ?, ?, ?)",
		file.Folder, file.Name, file.Size, file.Changed.UnixNano(), found.Hz, found.Drop, found.Rest)
	return err
}

// suspectFolders are the folders with a file the rule suspects.
const suspectFolders = "c.folder IN (SELECT folder FROM cutoffs WHERE hz BETWEEN ? AND ? AND drop_db >= ? AND rest_db <= ?)"

// Cutoffs returns the measures of the files that are still the same, by folder,
// of the folders that are meant.
func (r *Albums) Cutoffs(rule model.CutRule, among model.CutFolders) (map[string]model.FolderCuts, error) {
	var args []any
	where := ""
	if among != model.CutAll {
		where, args = " WHERE "+suspectFolders, []any{rule.LowHz, rule.HighHz, rule.Drop, rule.Rest}
	}
	if among == model.CutHidden {
		where += " AND c.folder IN (SELECT folder FROM fake_hidden)"
	}
	return r.measured(where, args)
}

// CutoffsOf are the measures of one folder.
func (r *Albums) CutoffsOf(folder string) (model.FolderCuts, error) {
	found, err := r.measured(" WHERE c.folder = ?", []any{folder})
	return found[folder], err
}

// measured reads the measures the clause picks, and whether each folder is
// hidden as it measures now.
func (r *Albums) measured(where string, args []any) (map[string]model.FolderCuts, error) {
	rows, err := r.db.Query("SELECT c.folder, c.hz, c.drop_db, c.rest_db, ifnull(h.measured, '') FROM cutoffs c"+
		" JOIN files f ON "+sameCut+" LEFT JOIN fake_hidden h ON h.folder = c.folder"+where+" ORDER BY c.folder, c.name", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.FolderCuts{}
	lines, hidden := map[string][]string{}, map[string]string{}
	for rows.Next() {
		var folder, stamp string
		var c model.Cutoff
		if err := rows.Scan(&folder, &c.Hz, &c.Drop, &c.Rest, &stamp); err != nil {
			return nil, err
		}
		m := out[folder]
		m.Cuts = append(m.Cuts, c)
		out[folder] = m
		if stamp != "" {
			lines[folder], hidden[folder] = append(lines[folder], stampCut(c)), stamp
		}
	}
	for folder, now := range lines {
		m := out[folder]
		m.Hidden = stampOf(now) == hidden[folder]
		out[folder] = m
	}
	return out, rows.Err()
}

// stampCut is the line of a file in what stands for the measures of a folder.
func stampCut(c model.Cutoff) string { return fmt.Sprintf("%d %g %g", c.Hz, c.Drop, c.Rest) }

// stampOf stands for the measures of a folder, whatever its files are named: a
// change of tags and a move keep it, other files do not.
func stampOf(lines []string) string {
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// HideFake keeps an album off the list of those made from lossy files, while
// its files measure as they do now.
func (r *Albums) HideFake(folder string) error {
	rows, err := r.db.Query("SELECT c.hz, c.drop_db, c.rest_db FROM cutoffs c JOIN files f ON "+sameCut+
		" WHERE c.folder = ?", folder)
	if err != nil {
		return err
	}
	defer rows.Close()

	var lines []string
	for rows.Next() {
		var c model.Cutoff
		if err := rows.Scan(&c.Hz, &c.Drop, &c.Rest); err != nil {
			return err
		}
		lines = append(lines, stampCut(c))
	}
	if err := rows.Err(); err != nil || len(lines) == 0 {
		return err
	}
	_, err = r.db.Exec("INSERT OR REPLACE INTO fake_hidden (folder, measured) VALUES (?, ?)", folder, stampOf(lines))
	return err
}

// ShowFakes brings all hidden albums back.
func (r *Albums) ShowFakes() error {
	_, err := r.db.Exec("DELETE FROM fake_hidden")
	return err
}
