package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
)

// auto stores no folder with a damaged file, also when its search was made
// before the files were checked (E-13); a whole one goes in. The owner may
// still store it.
func TestImportSureDamaged(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/cut", "auto/cut before", "auto/whole")
	for _, folder := range []string{"auto/cut", "auto/cut before"} {
		file := filepath.Join(folders[model.RootInbox], folder, "track 1.flac")
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(file, info.Size()-3); err != nil {
			t.Fatal(err)
		}
	}
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/cut": 100, "auto/cut before": 100, "auto/whole": 100})
	old := stored(t, matches)["auto/cut before"]
	old.Damaged = nil // as a search made before
	if err := matches.Set(old); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1 (auto/whole)", n)
	}
	notListed(t, a, "auto/whole")
	for _, folder := range []string{"auto/cut", "auto/cut before"} {
		if got := stored(t, matches)[folder].Damaged; len(got) != 1 || got[0].What != model.Frayed {
			t.Errorf("%s: %v, want one file frayed", folder, got)
		}
	}

	if _, err := a.inbox.Preview(ctx, "auto/cut", "", model.OriginOwner); err != nil {
		t.Errorf("the owner's preview: %v", err)
	}
}
