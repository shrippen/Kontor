package repos

import (
	"database/sql"

	"kontor/internal/db"
	"kontor/internal/model"
)

// Plugins holds what Kontor keeps of each plugin.
type Plugins struct{ db *sql.DB }

// NewPlugins returns the store on d.
func NewPlugins(d *sql.DB) *Plugins { return &Plugins{db: d} }

// Use says whether a plugin is asked.
type Use int

const (
	Off Use = iota
	On
)

// All returns the plugins in their order.
func (r *Plugins) All() ([]model.PluginRow, error) {
	rows, err := r.db.Query("SELECT name, place, enabled, access FROM plugins ORDER BY place, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.PluginRow
	for rows.Next() {
		var row model.PluginRow
		if err := rows.Scan(&row.Name, &row.Place, &row.Enabled, &row.Access); err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// Add puts a new plugin last and turns it on; a known one stays as it is.
func (r *Plugins) Add(name string) error {
	_, err := r.db.Exec(`INSERT OR IGNORE INTO plugins (name, place, enabled)
		SELECT ?, coalesce(max(place) + 1, 0), 1 FROM plugins`, name)
	return err
}

// Order gives the named plugins the places 0, 1, 2 ...
func (r *Plugins) Order(names []string) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for place, name := range names {
			if _, err := tx.Exec("UPDATE plugins SET place = ? WHERE name = ?", place, name); err != nil {
				return err
			}
		}
		return nil
	})
}

// Enable turns a plugin on or off.
func (r *Plugins) Enable(name string, use Use) error {
	_, err := r.db.Exec("UPDATE plugins SET enabled = ? WHERE name = ?", use == On, name)
	return err
}

// SetAccess stores the sealed session and settings of a plugin.
func (r *Plugins) SetAccess(name string, sealed []byte) error {
	_, err := r.db.Exec("UPDATE plugins SET access = ? WHERE name = ?", sealed, name)
	return err
}
