package db

import (
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/ncruces/go-sqlite3"
)

// MetaPassword in meta: the hash of the password.
const MetaPassword = "password"

// Source says whose password holds once a copy is restored.
type Source int

const (
	FromReplaced Source = iota // that of the replaced database
	FromCopy                   // that of the copy: the replaced one has none, or is damaged
)

// Access is who gets in once a copy is restored.
type Access struct {
	Password Source
	Tokens   int // of the API, all from the replaced database
}

// keepAccess has the copy at part let in whom the replaced database lets in, and
// nobody else: what the owner revoked since the copy was made would hold again.
// Everyone is signed out. "" for replaced means there is none. What is damaged
// there is left out, tokens and password each by itself; any other error, as
// of a full disk, is returned: the old password must not hold because of it.
func keepAccess(part, replaced string) (access Access, err error) {
	access.Password = FromCopy
	d, err := Open(part) // up to date, so it holds all a token of now has
	if err != nil {
		return access, err
	}
	defer func() { err = errors.Join(err, d.Close()) }()
	d.SetMaxOpenConns(1) // ATTACH is of a connection
	d.SetMaxIdleConns(1)

	if _, err := d.Exec("DELETE FROM sessions; DELETE FROM api_tokens"); err != nil {
		return access, err
	}
	if replaced != "" {
		if access, err = takeAccess(d, replaced); err != nil {
			return access, fmt.Errorf("take over who gets in: %w", err)
		}
	}
	// One file is left, nothing beside it.
	var mode string
	return access, d.QueryRow("PRAGMA main.journal_mode = delete").Scan(&mode)
}

// takeAccess copies tokens and password from the replaced database.
func takeAccess(d *sql.DB, replaced string) (access Access, err error) {
	access.Password = FromCopy
	if _, err := d.Exec("ATTACH ? AS now", replaced); err != nil {
		return access, unlessDamaged(err)
	}
	defer func() {
		_, left := d.Exec("DETACH now")
		err = errors.Join(err, unlessDamaged(left))
	}()

	tokens, err := takeRows(d, "api_tokens", []string{"id", "name", "hash", "created"}, "")
	if err != nil {
		return access, err
	}
	access.Tokens = tokens
	passwords, err := takeRows(d, "meta", []string{"name", "value"}, "WHERE name = '"+MetaPassword+"'")
	if passwords > 0 {
		access.Password = FromReplaced
	}
	return access, err
}

// takeRows copies rows of a table, in the columns both databases have: an older
// one has fewer, a newer one more. None if the table lacks a needed column, as
// one of another program, or is damaged.
func takeRows(d *sql.DB, table string, needed []string, where string) (int, error) {
	columns, err := sharedColumns(d, table)
	if err != nil {
		return 0, unlessDamaged(err)
	}
	for _, name := range needed {
		if !slices.Contains(columns, name) {
			return 0, nil
		}
	}

	list := strings.Join(columns, ", ")
	took, err := d.Exec("INSERT OR REPLACE INTO main." + table + " (" + list + ") SELECT " + list + " FROM now." + table + " " + where)
	if err != nil {
		return 0, unlessDamaged(err)
	}
	n, err := took.RowsAffected()
	return int(n), err
}

func sharedColumns(d *sql.DB, table string) ([]string, error) {
	rows, err := d.Query("SELECT name FROM pragma_table_info(?1, 'now') WHERE name IN (SELECT name FROM pragma_table_info(?1, 'main'))", table)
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

// unlessDamaged drops an error by which SQLite says that the file is damaged or
// no database. The copy was checked before, so it is about the replaced one.
func unlessDamaged(err error) error {
	if errors.Is(err, sqlite3.CORRUPT) || errors.Is(err, sqlite3.NOTADB) {
		slog.Warn("the replaced database is damaged: not all who may use it are known", "err", err)
		return nil
	}
	return err
}
