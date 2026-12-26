package repos

import (
	"database/sql"
	"errors"

	"kontor/internal/model"
)

// renewAlbum is putAlbum that, if keep says so, carries the row of "revised"
// over: it goes with the album it belongs to, as long as that is of the same
// release.
func renewAlbum(tx *sql.Tx, run execer, entry model.Entry, keep bool) error {
	if !keep {
		return putAlbum(run, entry)
	}
	folder := entry.Album.Folder
	var asked, due int64
	var changes string
	err := tx.QueryRow(`SELECT v.asked, v.due, v.changes FROM revised v JOIN albums a ON a.folder = v.folder
		WHERE v.folder = ? AND a.release_id = ?`, folder, entry.Album.ReleaseID).Scan(&asked, &due, &changes)
	if errors.Is(err, sql.ErrNoRows) {
		return putAlbum(run, entry)
	}
	if err != nil {
		return err
	}

	if err := putAlbum(run, entry); err != nil {
		return err
	}
	_, err = run.Exec("INSERT INTO revised (folder, asked, due, changes) VALUES (?, ?, ?, ?)", folder, asked, due, changes)
	return err
}
