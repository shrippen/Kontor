package db

import (
	"database/sql"
	"errors"
	"log/slog"
	"strings"
)

// MetaPassword in meta: the hash of the password.
const MetaPassword = "password"

// Access says whose password holds once a copy is restored.
type Access int

const (
	AccessNow  Access = iota // that of the replaced database
	AccessCopy               // that of the copy: the replaced one has none, or cannot be read
)

// keepAccess has the copy at part let in whom the database at now lets in, and
// nobody else: what the owner revoked since the copy was made would hold again.
// Everyone is signed out. "" for now means there is no database. If it cannot be
// read no token of the copy holds, as nobody knows which were revoked.
func keepAccess(part, now string) (access Access, err error) {
	d, err := Open(part) // up to date, so it holds all a token of now has
	if err != nil {
		return AccessCopy, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	d.SetMaxOpenConns(1) // ATTACH is of a connection
	d.SetMaxIdleConns(1)

	if _, err := d.Exec("DELETE FROM sessions; DELETE FROM api_tokens"); err != nil {
		return AccessCopy, err
	}
	access = AccessCopy
	if now != "" {
		if access, err = takeAccess(d, now); err != nil {
			slog.Warn("cannot read who may use the replaced database", "err", err)
			access = AccessCopy
		}
	}
	// One file is left, nothing beside it.
	var mode string
	return access, d.QueryRow("PRAGMA main.journal_mode = delete").Scan(&mode)
}

// takeAccess copies password and tokens from the database at now: all or nothing.
func takeAccess(d *sql.DB, now string) (access Access, err error) {
	if _, err := d.Exec("ATTACH ? AS now", now); err != nil {
		return AccessCopy, err
	}
	defer func() {
		_, left := d.Exec("DETACH now")
		err = errors.Join(err, left)
	}()

	access = AccessCopy
	err = Tx(d, func(tx *sql.Tx) error {
		columns, err := tokenColumns(tx)
		if err != nil {
			return err
		}
		if len(columns) > 0 {
			list := strings.Join(columns, ", ")
			if _, err := tx.Exec("INSERT INTO main.api_tokens (" + list + ") SELECT " + list + " FROM now.api_tokens"); err != nil {
				return err
			}
		}
		took, err := tx.Exec("INSERT OR REPLACE INTO main.meta (name, value) SELECT name, value FROM now.meta WHERE name = ?", MetaPassword)
		if err != nil {
			return err
		}
		n, err := took.RowsAffected()
		if n > 0 {
			access = AccessNow
		}
		return err
	})
	return access, err
}

// tokenColumns are those the table of tokens in now has; none if it is older
// than the table.
func tokenColumns(tx *sql.Tx) ([]string, error) {
	rows, err := tx.Query("SELECT name FROM pragma_table_info('api_tokens', 'now')")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
