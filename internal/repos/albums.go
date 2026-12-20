package repos

import (
	"database/sql"

	"kontor/internal/model"
)

// Albums reads the catalogue.
type Albums struct{ db *sql.DB }

// NewAlbums returns the store on d.
func NewAlbums(d *sql.DB) *Albums { return &Albums{db: d} }

// Get returns the album in a folder; sql.ErrNoRows if there is none.
func (r *Albums) Get(folder string) (model.Album, error) {
	album := model.Album{Folder: folder}
	err := r.db.QueryRow("SELECT artist, title, year, type, release_id, tracks FROM albums WHERE folder = ?", folder).
		Scan(&album.Artist, &album.Title, &album.Year, &album.Type, &album.ReleaseID, &album.Tracks)
	return album, err
}

func putAlbum(tx *sql.Tx, folder string, album *model.Album) error {
	if album == nil {
		_, err := tx.Exec("DELETE FROM albums WHERE folder = ?", folder)
		return err
	}
	_, err := tx.Exec(`INSERT OR REPLACE INTO albums (folder, artist, title, year, type, release_id, tracks)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		folder, album.Artist, album.Title, album.Year, album.Type, album.ReleaseID, album.Tracks)
	return err
}
