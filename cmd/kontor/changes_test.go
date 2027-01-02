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

// A book with a file that lacks its last moment replaces nothing: it is told in
// words of its own.
func TestShowFrayed(t *testing.T) {
	var out strings.Builder
	printChange(&out, model.Change{Library: "Novels", Kind: model.ChangeImport, Title: "Fog", Doubts: []model.Doubt{{Kind: model.DoubtFrayed, Name: "2.mp3"}}})
	if got := out.String(); !strings.Contains(got, "lacks at most its last moment: 2.mp3") || strings.Contains(got, "better") {
		t.Errorf("%s", got)
	}
}
