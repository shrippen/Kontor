package db

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
)

// What was found cut or holed is checked anew by finer rules, and counts as
// damaged until then.
func TestCheckedAnew(t *testing.T) {
	names, err := fs.Glob(migrations, "migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "kontor.db")
	aged(t, path, slices.Index(names, "migrations/0090_frayed.sql"), `INSERT INTO checked (folder, name, size, changed, damage)
		VALUES ('A', '1', 1, 1, ''), ('A', '2', 1, 1, 'cut'), ('A', '3', 1, 1, 'holed'), ('A', '4', 1, 1, 'alien')`)

	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var kept string
	if err := d.QueryRow("SELECT group_concat(name || damage || again, ' ') FROM (SELECT * FROM checked ORDER BY name)").Scan(&kept); err != nil || kept != "10 2cut1 3holed1 4alien0" {
		t.Errorf("kept %q, %v", kept, err)
	}
}
