package testkit

import (
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"kontor/internal/db"
)

// blank gives the bytes of a new database with every migration run.
var blank = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "kontor-blank-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)

	path := filepath.Join(dir, "kontor.db")
	d, err := db.Open(path)
	if err != nil {
		return nil, err
	}
	// Closing the last connection moves everything from the log into the file.
	if err := d.Close(); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
})

// Database opens a new database of its own for a test, see NewDatabase.
func Database(t testing.TB) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kontor.db")
	NewDatabase(t, path)
	d, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// NewDatabase writes a new, empty database to path. The migrations run once
// for all tests of a package: under the race detector they take most of a
// second.
func NewDatabase(t testing.TB, path string) {
	t.Helper()
	data, err := blank()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
