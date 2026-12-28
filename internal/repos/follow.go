package repos

import (
	"database/sql"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"kontor/internal/model"
)

// What hangs on the folder of an album goes with it when a move takes it
// elsewhere, or an undo brings it back (S-03):
//
//	by folder:       date and source, protected fields, comparison, pick,
//	                 hidden and known differences, plain lyrics, hidden fakes,
//	                 lossy ones and other sounds
//	by folder, name: instrumental, damage check, lyrics found, fingerprints,
//	                 doubles, no loudness, cutoffs, what was heard
//	by owner:        pictures found for the cover, "album:<folder>", and the
//	                 places of those that lie on the disk
//
// A folder whose tracks part into several, as two discs that lie flat, gives
// each of them all it has; taken back they are one again. The folders its other
// files go to, such as the one above the discs, get nothing.
//
// The rows of the catalogue are read anew from the files.

var byFolder = []string{"album_notes", "kept_fields", "compared", "picked", "revised_hidden", "plain", "fake_hidden", "lossy_hidden", "heard_hidden"}

var byFile = []string{"track_notes", "checked", "lyric_finds", "prints", "doubles", "no_loudness", "cutoffs", "heard"}

var byOwner = []string{"picture_offers", "picture_looks"}

// ownedBy is the owner of what belongs to an album, as the service of the
// covers writes it.
const ownedBy = "album:"

// shifted is a file of an album before and after.
type shifted struct{ folder, name, toFolder, toName string }

// follow moves what Kontor knows about an album with its files. Call restore
// once the albums are in the catalogue at their new places.
func follow(tx *sql.Tx, change model.Change) (restore func() error, err error) {
	restore = func() error { return nil }
	if !change.Moves() {
		return restore, nil
	}

	files := shiftedBy(change)
	folders, err := foldersOf(tx, files)
	if err != nil {
		return restore, err
	}
	for _, table := range byFile {
		for _, f := range files {
			if _, err := tx.Exec("UPDATE OR REPLACE "+table+" SET folder = ?, name = ? WHERE folder = ? AND name = ?",
				f.toFolder, f.toName, f.folder, f.name); err != nil {
				return restore, err
			}
		}
	}

	if err := followPlaces(tx, change.Steps); err != nil {
		return restore, err
	}
	var revised []func() error
	for _, from := range slices.Sorted(maps.Keys(folders)) {
		for _, to := range folders[from] {
			put, err := keepRevised(tx, from, to)
			if err != nil {
				return restore, err
			}
			revised = append(revised, put)
		}
		if err := give(tx, from, folders[from]); err != nil {
			return restore, err
		}
	}
	return func() error {
		for _, put := range revised {
			if err := put(); err != nil {
				return err
			}
		}
		return nil
	}, nil
}

// followPlaces keeps the pictures that are offered where they lie, those of
// an artist too.
func followPlaces(tx *sql.Tx, steps []model.Step) error {
	for _, step := range steps {
		if _, err := tx.Exec("UPDATE picture_offers SET place = ? WHERE place = ?", step.To.String(), step.From.String()); err != nil {
			return err
		}
	}
	return nil
}

// give hands what a folder has to the folders its files go to.
func give(tx *sql.Tx, from string, to []string) error {
	for _, table := range byFolder {
		if err := hand(tx, table, "folder", from, to); err != nil {
			return err
		}
	}
	for _, table := range byOwner {
		owners := make([]string, len(to))
		for i, folder := range to {
			owners[i] = ownedBy + folder
		}
		if err := hand(tx, table, "owner", ownedBy+from, owners); err != nil {
			return err
		}
	}
	return nil
}

// hand renames the rows of a table whose key is from to the first of to, and
// copies them for the others.
func hand(tx *sql.Tx, table, key, from string, to []string) error {
	if len(to) > 1 {
		columns, err := columnsOf(tx, table)
		if err != nil {
			return err
		}
		values := slices.Clone(columns)
		values[slices.Index(values, key)] = "?"
		for _, other := range to[1:] {
			if _, err := tx.Exec("INSERT OR REPLACE INTO "+table+" ("+strings.Join(columns, ", ")+") SELECT "+
				strings.Join(values, ", ")+" FROM "+table+" WHERE "+key+" = ?", other, from); err != nil {
				return err
			}
		}
	}
	_, err := tx.Exec("UPDATE OR REPLACE "+table+" SET "+key+" = ? WHERE "+key+" = ?", to[0], from)
	return err
}

func columnsOf(tx *sql.Tx, table string) ([]string, error) {
	rows, err := tx.Query("SELECT * FROM " + table + " LIMIT 0")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return rows.Columns()
}

// shiftedBy are the files a move takes from the folder it leaves. A file from
// beside it, such as the picture of the artist, names no album.
func shiftedBy(change model.Change) (files []shifted) {
	left, _ := change.Route()
	for _, step := range change.Steps {
		if !strings.HasPrefix(step.From.Rel, left+"/") {
			continue
		}
		files = append(files, shifted{folder: path.Dir(step.From.Rel), name: path.Base(step.From.Rel),
			toFolder: path.Dir(step.To.Rel), toName: path.Base(step.To.Rel)})
	}
	return files
}

// foldersOf are the folders each folder goes to, in order: those of its tracks,
// or of all its files if it has none. Call it before the catalogue is read anew.
func foldersOf(tx *sql.Tx, files []shifted) (map[string][]string, error) {
	all, tracks := map[string][]string{}, map[string][]string{}
	for _, f := range files {
		var track bool
		if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM tracks WHERE folder = ? AND name = ?)", f.folder, f.name).Scan(&track); err != nil {
			return nil, err
		}
		if track {
			add(tracks, f.folder, f.toFolder)
		}
		add(all, f.folder, f.toFolder)
	}
	maps.Copy(all, tracks)

	// A folder that stays has nothing to hand on.
	for from, to := range all {
		to = slices.DeleteFunc(to, func(folder string) bool { return folder == from })
		slices.Sort(to)
		if all[from] = to; len(to) == 0 {
			delete(all, from)
		}
	}
	return all, nil
}

func add(folders map[string][]string, from, to string) {
	if !slices.Contains(folders[from], to) {
		folders[from] = append(folders[from], to)
	}
}

// keepRevised takes what MusicBrainz was found to say otherwise of an album:
// that row goes with the album of the catalogue, so it is put back once the
// new one is there.
func keepRevised(tx *sql.Tx, from, to string) (put func() error, err error) {
	var asked, due int64
	var changes string
	err = tx.QueryRow("SELECT asked, due, changes FROM revised WHERE folder = ?", from).Scan(&asked, &due, &changes)
	if errors.Is(err, sql.ErrNoRows) {
		return func() error { return nil }, nil
	}
	return func() error {
		_, err := tx.Exec(`INSERT OR REPLACE INTO revised (folder, asked, due, changes)
			SELECT folder, ?, ?, ? FROM albums WHERE folder = ?`, asked, due, changes, to)
		return err
	}, err
}
