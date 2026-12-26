package repos

import (
	"database/sql"

	"kontor/internal/db"
)

// Picked returns the folders of the albums the owner picked that the
// catalogue still has, by folder name.
func (r *Albums) Picked() ([]string, error) {
	return r.folders("SELECT folder FROM picked WHERE folder IN (SELECT folder FROM albums) ORDER BY folder")
}

// Pick adds albums to the picked ones.
func (r *Albums) Pick(folders []string) error {
	return r.eachPick("INSERT OR IGNORE INTO picked (folder) VALUES (?)", folders)
}

// Unpick takes albums from the picked ones.
func (r *Albums) Unpick(folders []string) error {
	return r.eachPick("DELETE FROM picked WHERE folder = ?", folders)
}

// DropPicked picks no album any more.
func (r *Albums) DropPicked() error {
	_, err := r.db.Exec("DELETE FROM picked")
	return err
}

func (r *Albums) eachPick(query string, folders []string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		statement, err := tx.Prepare(query)
		if err != nil {
			return err
		}
		defer statement.Close()

		for _, folder := range folders {
			if _, err := statement.Exec(folder); err != nil {
				return err
			}
		}
		return nil
	})
}
