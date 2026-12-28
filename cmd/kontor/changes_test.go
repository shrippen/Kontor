package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The list of changes says when each ended, not when it was planned.
func TestChangesByEnd(t *testing.T) {
	folders := testkit.Folders(t)
	config(t, folders, true)
	d, err := db.Open(filepath.Join(configDir(), dbName))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	planned := time.Date(2026, 1, 2, 3, 4, 0, 0, time.Local)
	ended := planned.AddDate(0, 0, 3)
	id, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeEdit, State: model.StateApplied, Title: "Fog", Folder: "Ann/Fog", Created: planned})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE changes SET ended = ? WHERE id = ?", ended.Unix(), id); err != nil {
		t.Fatal(err)
	}

	if out := kontor(t, "changes"); !strings.Contains(out, "2026-01-05 03:04") {
		t.Errorf("history:\n%s", out)
	}
}
