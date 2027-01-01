package repos

import (
	"database/sql"

	"kontor/internal/db"
)

// Secrets holds the sealed keys of other services, by name.
type Secrets struct{ db *sql.DB }

// NewSecrets returns the store on d.
func NewSecrets(d *sql.DB) *Secrets { return &Secrets{db: d} }

// All returns every sealed secret.
func (r *Secrets) All() (map[string][]byte, error) {
	out := map[string][]byte{}
	err := eachRow(r.db, "SELECT name, sealed FROM secrets", nil, func(row scanner) error {
		var name string
		var sealed []byte
		err := row.Scan(&name, &sealed)
		out[name] = sealed
		return err
	})
	return out, err
}

// Put stores all given secrets or none; an empty one removes what was there.
func (r *Secrets) Put(sealed map[string][]byte) error {
	return db.Tx(r.db, func(tx *sql.Tx) error {
		for name, text := range sealed {
			query, args := "DELETE FROM secrets WHERE name = ?", []any{name}
			if len(text) > 0 {
				query, args = "INSERT INTO secrets (name, sealed) VALUES (?, ?) ON CONFLICT (name) DO UPDATE SET sealed = excluded.sealed", []any{name, text}
			}
			if _, err := tx.Exec(query, args...); err != nil {
				return err
			}
		}
		return nil
	})
}
