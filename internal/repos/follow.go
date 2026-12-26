package repos

import (
	"database/sql"
	"errors"
	"path"
	"strings"

	"kontor/internal/model"
)

// What hangs on the folder of an album goes with it when a move takes it
// elsewhere, or an undo brings it back (S-03):
//
//	by folder:       date and source, protected fields, comparison, pick,
//	                 hidden and known differences, plain lyrics
//	by folder, name: instrumental, damage check, lyrics found, fingerprints,
//	                 doubles
//	by owner:        pictures found for the cover, "album:<folder>", and the
//	                 places of those that lie on the disk
//
// The rows of the catalogue are read anew from the files.

var byFolder = []string{"album_notes", "kept_fields", "compared", "picked", "revised_hidden", "plain"}

var byFile = []string{"track_notes", "checked", "lyric_finds", "prints", "doubles"}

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

	files, folders := shiftedBy(change)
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
	for from, to := range folders {
		for _, table := range byFolder {
			if _, err := tx.Exec("UPDATE OR REPLACE "+table+" SET folder = ? WHERE folder = ?", to, from); err != nil {
				return restore, err
			}
		}
		for _, table := range byOwner {
			if _, err := tx.Exec("UPDATE OR REPLACE "+table+" SET owner = ? WHERE owner = ?", ownedBy+to, ownedBy+from); err != nil {
				return restore, err
			}
		}
		put, err := keepRevised(tx, from, to)
		if err != nil {
			return restore, err
		}
		revised = append(revised, put)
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

// shiftedBy are the files a move takes from the folder it leaves, and the
// folders they go from and to. A file from beside it, such as the picture of
// the artist, names no album.
func shiftedBy(change model.Change) (files []shifted, folders map[string]string) {
	left, _ := change.Route()
	folders = map[string]string{}
	for _, step := range change.Steps {
		if !strings.HasPrefix(step.From.Rel, left+"/") {
			continue
		}
		f := shifted{folder: path.Dir(step.From.Rel), name: path.Base(step.From.Rel),
			toFolder: path.Dir(step.To.Rel), toName: path.Base(step.To.Rel)}
		files = append(files, f)
		if f.folder != f.toFolder {
			folders[f.folder] = f.toFolder
		}
	}
	return files, folders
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
