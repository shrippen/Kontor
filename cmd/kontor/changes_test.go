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
	log := repos.NewChanges(d)
	id, err := log.Add(model.Change{Kind: model.ChangeEdit, State: model.StateApplied, Title: "Fog", Folder: "Ann/Fog", Created: planned})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec("UPDATE changes SET ended = ? WHERE id = ?", ended.Unix(), id); err != nil {
		t.Fatal(err)
	}

	// Planned after it, and over before it.
	if _, err := log.Add(model.Change{Kind: model.ChangeEdit, State: model.StateApplied, Title: "Sea", Folder: "Ann/Sea", Created: planned.AddDate(0, 0, 1)}); err != nil {
		t.Fatal(err)
	}

	out := kontor(t, "changes")
	if !strings.Contains(out, "2026-01-05 03:04") || strings.Index(out, "Fog") > strings.Index(out, "Sea") {
		t.Errorf("history:\n%s", out)
	}
}
