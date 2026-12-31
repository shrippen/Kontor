// Package db opens kontor.db and applies migrations. SQLite runs in WAL
// mode: pages read while a run writes. The driver needs no cgo.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"slices"

	"github.com/ncruces/go-sqlite3/driver"
)

//go:embed migrations/*.sql
var migrations embed.FS

// A write waits a minute for the lock of the writer. Who holds it waits for the disk, and a
// cheap SSD stalls for many seconds at times; a check that gives up is lost for the night (#428).
const pragmas = "_pragma=busy_timeout(60000)&_pragma=journal_mode(wal)&_pragma=synchronous(full)&_pragma=foreign_keys(on)&_txlock=immediate"

// Open opens the database, creating it if needed, and brings it up to date.
func Open(path string) (*sql.DB, error) {
	dsn := (&url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: pragmas}).String()
	d, err := driver.Open(dsn, functions)
	if err != nil {
		return nil, err
	}
	if err := migrate(d); err != nil {
		d.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	// Only the owner may read it: it holds the password's hash. Reading
	// in WAL mode has made the -wal and -shm files by now.
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(name, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			d.Close()
			return nil, err
		}
	}
	return d, nil
}

// migrate runs every file newer than the database. user_version counts the
// files already run.
func migrate(d *sql.DB) error {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		return err
	}
	slices.Sort(names)

	// In one transaction, so two processes starting together do not collide.
	return Tx(d, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		if version > len(names) {
			return fmt.Errorf("database version %d is newer than this program (%d)", version, len(names))
		}

		for _, name := range names[version:] {
			script, err := migrations.ReadFile(name)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(string(script)); err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
		}
		_, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", len(names)))
		return err
	})
}

// Tx runs fn as one unit: all of it or nothing.
func Tx(d *sql.DB, fn func(*sql.Tx) error) error {
	return TxWithin(context.Background(), d, fn)
}

// TxWithin is Tx that ctx ends, also while it waits for the lock of the writer.
func TxWithin(ctx context.Context, d *sql.DB, fn func(*sql.Tx) error) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// After a commit this does nothing.
	defer tx.Rollback()

	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
