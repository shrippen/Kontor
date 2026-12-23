package repos

import (
	"database/sql"

	"kontor/internal/db"
	"kontor/internal/model"
)

// SetTree replaces what the last scan found beside the albums: the files of
// the folders without music (none of an empty folder), the folders that hold
// something the scan did not read, and the foreign files.
func (r *Albums) SetTree(bare map[string][]model.File, unread []string, foreign []model.AlbumFile) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec("DELETE FROM bare_files; DELETE FROM foreign_files"); err != nil {
			return err
		}
		insert, err := tx.Prepare("INSERT INTO bare_files (folder, name, size) VALUES (?, ?, ?)")
		if err != nil {
			return err
		}
		defer insert.Close()
		for folder, files := range bare {
			if files != nil && len(files) == 0 {
				files = []model.File{{}}
			}
			for _, f := range files {
				if _, err := insert.Exec(folder, f.Name, f.Size); err != nil {
					return err
				}
			}
		}
		for _, folder := range unread {
			if _, err := tx.Exec("INSERT INTO bare_files (folder, name, size, unread) VALUES (?, '', 0, 1) ON CONFLICT DO UPDATE SET unread = 1", folder); err != nil {
				return err
			}
		}
		for _, f := range foreign {
			if _, err := tx.Exec("INSERT INTO foreign_files (folder, name, size) VALUES (?, ?, ?)", f.Folder, f.Name, f.Size); err != nil {
				return err
			}
		}
		return nil
	})
}

// BareFolders returns what the folders without music hold themselves.
func (r *Albums) BareFolders() (map[string]model.Bare, error) {
	rows, err := r.db.Query("SELECT folder, sum(name <> ''), max(unread) FROM bare_files GROUP BY folder")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]model.Bare{}
	for rows.Next() {
		var folder string
		var b model.Bare
		if err := rows.Scan(&folder, &b.Files, &b.Unread); err != nil {
			return nil, err
		}
		out[folder] = b
	}
	return out, rows.Err()
}

// Foreign returns the files that do not belong to the music, by folder.
func (r *Albums) Foreign() ([]model.AlbumFile, error) {
	return r.placed("SELECT folder, name, size FROM foreign_files ORDER BY folder, name")
}

// FilesIn returns the files that lie in a folder itself. The foreign ones
// count on their own: an album that left the catalogue took its files along.
func (r *Albums) FilesIn(folder string) ([]model.AlbumFile, error) {
	return r.placed(`SELECT folder, name, size FROM files WHERE folder = ?1
		UNION SELECT folder, name, size FROM bare_files WHERE folder = ?1 AND name <> ''
		UNION SELECT folder, name, size FROM foreign_files WHERE folder = ?1 ORDER BY name`, folder)
}

func (r *Albums) placed(query string, args ...any) ([]model.AlbumFile, error) {
	rows, err := r.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.AlbumFile
	for rows.Next() {
		var f model.AlbumFile
		if err := rows.Scan(&f.Folder, &f.Name, &f.Size); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
