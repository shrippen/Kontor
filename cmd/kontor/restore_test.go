package main

import (
	"context"
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/testkit"
)

// restore lists the copies of both folders and puts one in place by its name,
// also when kontor.db cannot be opened any more, but not beside the server
// (A-04).
func TestRestore(t *testing.T) {
	config(t, testkit.Folders(t), true)
	second := t.TempDir()
	settingsText(t, func(text string) string { return "database_copy: " + second + "\n" + text })
	dir := os.Getenv(configEnv)
	day := time.Date(2026, 12, 20, 3, 0, 0, 0, time.UTC)
	onDatabase(t, func(d *sql.DB) {
		run1(t, d, "INSERT INTO meta (name, value) VALUES ('mark', 'x')")
		if err := db.Backup(d, filepath.Join(dir, backupDir), day); err != nil {
			t.Fatal(err)
		}
		if err := db.Mirror(filepath.Join(dir, backupDir), second, day); err != nil {
			t.Fatal(err)
		}
	})
	const name = "kontor-2026-12-20.db"
	list := kontor(t, "restore")
	for _, want := range []string{filepath.Join(dir, backupDir, name), filepath.Join(second, name)} {
		if !strings.Contains(list, want) {
			t.Errorf("list lacks %s:\n%s", want, list)
		}
	}

	path := filepath.Join(dir, dbName)
	if err := os.WriteFile(path, []byte(strings.Repeat("torn ", 1000)), 0o600); err != nil {
		t.Fatal(err)
	}
	release, err := lockConfig(dir) // as serve holds it
	if err != nil {
		t.Fatal(err)
	}
	if err := run(context.Background(), []string{"restore", name}, io.Discard); err != errRuns {
		t.Errorf("beside the server: %v", err)
	}
	release()

	if out := kontor(t, "restore", name); !strings.Contains(out, path+".before-") {
		t.Errorf("does not name what it kept:\n%s", out)
	} else if !strings.Contains(out, "the password is that of the copy") {
		t.Errorf("does not say which password holds:\n%s", out)
	}
	onDatabase(t, func(d *sql.DB) {
		if n := count(t, d, "SELECT count(*) FROM meta WHERE name = 'mark' AND value = 'x'"); n != 1 {
			t.Error("not the copy")
		}
	})
}
