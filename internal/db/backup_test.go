package db

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// One copy a day, the last keepDays stay, each readable and only the
// owner's.
func TestBackup(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("INSERT INTO meta (name, value) VALUES ('mark', 'x')"); err != nil {
		t.Fatal(err)
	}

	dir := filepath.Join(t.TempDir(), "backups")
	start := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for day := range keepDays + 2 {
		for hour := range 2 {
			if err := Backup(d, dir, start.AddDate(0, 0, day).Add(time.Duration(hour)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}

	copies, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(copies) != keepDays || filepath.Base(copies[0]) != "kontor-2026-12-03.db" {
		t.Fatalf("copies %v", copies)
	}
	info, err := os.Stat(copies[0])
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v %v", info.Mode(), err)
	}

	again, err := Open(copies[len(copies)-1])
	if err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	var mark string
	if err := again.QueryRow("SELECT value FROM meta WHERE name = 'mark'").Scan(&mark); err != nil || mark != "x" {
		t.Errorf("copy: %q %v", mark, err)
	}
}
