package repos

import (
	"database/sql"
	"errors"
	"strings"

	"kontor/internal/model"
)

const (
	// metaShut names in meta the folders of the music nobody may look into; those of
	// the other libraries are "shut:name".
	metaShut = "shut"
	// shutSep parts them: no path has it.
	shutSep = "//"
)

// SetShut keeps which folders the last scan had no right to look into.
func (r *Albums) SetShut(shut model.Shut) error { return setShut(r.db, metaShut, shut) }

// Shut returns what SetShut kept.
func (r *Albums) Shut() (model.Shut, error) { return shutOf(r.db, metaShut) }

// SetShut keeps which folders the last scan had no right to look into.
func (r *Books) SetShut(shut model.Shut) error {
	return setShut(r.db, metaShut+":"+r.library, shut)
}

// Shut returns what SetShut kept.
func (r *Books) Shut() (model.Shut, error) { return shutOf(r.db, metaShut+":"+r.library) }

func setShut(d *sql.DB, name string, shut model.Shut) error {
	if shut == nil {
		_, err := d.Exec("DELETE FROM meta WHERE name = ?", name)
		return err
	}
	_, err := d.Exec("INSERT OR REPLACE INTO meta (name, value) VALUES (?, ?)", name, strings.Join(shut, shutSep))
	return err
}

func shutOf(d *sql.DB, name string) (model.Shut, error) {
	var value string
	err := d.QueryRow("SELECT value FROM meta WHERE name = ?", name).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return strings.Split(value, shutSep), nil
}
