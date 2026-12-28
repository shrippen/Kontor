package db

import (
	"bytes"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const oldPassword = "INSERT INTO meta (name, value) VALUES ('password', 'old')"

// A database that is whole but only for reading is read all the same.
func TestRestoreFromReadOnly(t *testing.T) {
	dir := t.TempDir()
	path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
	granted(t, from, oldPassword)
	granted(t, path, addPassword, addTokens)
	if err := os.Chmod(path, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Restore(path, from, restoreDay); err != nil {
		t.Fatal(err)
	}
	if got := access(t, path); len(got) != 3 || got[0] != "new" {
		t.Errorf("gets in: %q", got)
	}
}

// Whatever else goes wrong ends it, with nothing changed: the old password must
// not hold because the disk is full.
func TestRestoreAccessFails(t *testing.T) {
	dir := t.TempDir()
	path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
	granted(t, from, oldPassword, "CREATE TRIGGER full BEFORE INSERT ON api_tokens BEGIN SELECT RAISE(ABORT, 'disk is full'); END")
	granted(t, path, addPassword, addTokens)
	for range 2 {
		if _, _, err := Restore(path, from, restoreDay); err == nil {
			t.Error("no error")
		}
	}
	if got := access(t, path); len(got) != 3 || got[0] != "new" {
		t.Errorf("gets in: %q", got)
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

// What can be read counts: a newer program may have another column, and
// damage of the tokens says nothing against the password.
func TestRestoreAccessParts(t *testing.T) {
	for name, test := range map[string]struct {
		now  string
		want []string
	}{
		"a newer column": {"ALTER TABLE api_tokens ADD COLUMN color TEXT NOT NULL DEFAULT 'red'", []string{"new", "made since h3 write ann", "phone h1 read "}},
		"no table":       {"DROP TABLE api_tokens", []string{"new"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
			granted(t, from, oldPassword)
			granted(t, path, addPassword, addTokens, test.now)
			if _, _, err := Restore(path, from, restoreDay); err != nil {
				t.Fatal(err)
			}
			if got := access(t, path); !slices.Equal(got, test.want) {
				t.Errorf("gets in: %q, want %q", got, test.want)
			}
		})
	}
}

// Damage of the tokens alone: none holds, but the password is the new one.
func TestRestoreTokensDamaged(t *testing.T) {
	dir := t.TempDir()
	path, from := filepath.Join(dir, "kontor.db"), filepath.Join(dir, "copy.db")
	granted(t, from, oldPassword)
	granted(t, path, addPassword, addTokens)

	d, err := sql.Open("sqlite3", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	var page, size int64
	err = d.QueryRow("SELECT rootpage, (SELECT page_size FROM pragma_page_size) FROM sqlite_schema WHERE name = 'api_tokens'").Scan(&page, &size)
	if err := errors.Join(err, d.Close()); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteAt(bytes.Repeat([]byte{0xff}, int(size)), (page-1)*size)
	if err := errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}

	if _, got, err := Restore(path, from, restoreDay); err != nil || got != (Access{FromReplaced, 0}) {
		t.Errorf("%v, %v", got, err)
	}
	if got := access(t, path); !slices.Equal(got, []string{"new"}) {
		t.Errorf("gets in: %q", got)
	}
}
