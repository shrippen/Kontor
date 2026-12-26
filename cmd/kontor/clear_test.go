package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

// An imported folder leaves the inbox. A new one of its name is another
// album: neither the import nor an older preview holds it back.
func TestNewFolderOfOldName(t *testing.T) {
	const folder = "auto/new album"
	a, folders, matches := autoApp(t, folder)
	ctx := context.Background()
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{folder: 100})

	var out bytes.Buffer
	for range 2 {
		out.Reset()
		if err := a.do(ctx, &out, "preview", []string{folder, testRelease}); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(out.String(), "the originals go to the trash (3 files)") || strings.Contains(out.String(), "move inbox:") {
		t.Errorf("preview:\n%s", &out)
	}
	id, err := a.changes.Planned(folder)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Apply(id.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootInbox], folder)); !os.IsNotExist(err) {
		t.Errorf("the folder stayed: %v", err)
	}
	if held, err := a.changes.Planned(folder); err != nil || held.ID != 0 {
		t.Errorf("the older preview %d holds the folder (%v)", held.ID, err)
	}
	if tried, _, err := a.changes.Tried(folder); err != nil || tried != 0 {
		t.Errorf("tried %d %v", tried, err)
	}

	// Other names, so both fit into the trash within one second.
	testkit.Album(t, folders, folder, ".mp3", 2)
	if err := os.Remove(filepath.Join(folders[model.RootInbox], folder, "cover.jpg")); err != nil {
		t.Fatal(err)
	}
	withFading(t, a, folders, twoReleases(t), 1000)
	later := searchAll(t, a)
	makeSureAs(t, matches, folder, otherRelease)
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 2 {
		t.Errorf("%d imports, want 2: %q", n, stored(t, matches)[folder].Problem)
	}
}

// Another album in a folder of the old name, with the same cover, is not in
// the library. Brought back from the trash it waits for the owner, auto
// leaves it alone, and the owner can import it; taken back, again.
func TestAnotherAlbumBroughtBack(t *testing.T) {
	const folder = "auto/new album"
	a, folders, matches := autoApp(t, folder)
	ctx := context.Background()
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{folder: 100})
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}

	// The trash names a folder by the second: within the one of the import
	// the same folder is refused there.
	imported := time.Now().Unix()
	waitFor(t, "the next second", func() bool { return time.Now().Unix() > imported })
	testkit.Album(t, folders, folder, ".mp3", 2) // its cover.jpg is the same
	withFading(t, a, folders, twoReleases(t), 1000)
	searchAll(t, a)
	watching(t, a)
	if taken, _, err := a.inbox.AskTrash([]string{folder}); err != nil || taken != 1 {
		t.Fatalf("trash: taken %d, %v", taken, err)
	}
	waitFor(t, "the trash", gone(t, matches, folder))
	kontor(t, "undo", fmt.Sprint(shelved(t, a)))

	later = searchAll(t, a)
	makeSureAs(t, matches, folder, otherRelease)
	if err := a.inbox.Pass(ctx, later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if r := resultOf(t, a, folder); r.Import != model.StateUndone || !r.Askable {
		t.Errorf("import %q, askable %v, want undone and askable", r.Import, r.Askable)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1: auto took it", n)
	}

	for range 2 {
		p, err := a.inbox.Preview(ctx, folder, otherRelease, model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.changes.Apply(p.Change.ID); err != nil {
			t.Fatalf("import by hand: %v", err)
		}
		if _, err := a.changes.Undo(p.Change.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// importWait lets a folder count as quiet.
const importWait = 2 * time.Minute

// The tracks a join leaves behind are not imported by auto: the folder
// waits for the owner until it is written to again.
func TestAutoLeavesLeftovers(t *testing.T) {
	const folder = "auto/new album"
	a, folders, matches := joinApp(t, folder)
	searchAll(t, a)
	joinSure(t, matches, folder, 80)
	watching(t, a)
	partAlbum(t, a, folders)
	if err := a.inbox.AskPreview(folder, testRelease, prepare.PreviewJoin, importTarget); err != nil {
		t.Fatal(err)
	}
	if err := a.inbox.AskStore(folder, planned(t, a, folder, 0)); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the leftovers noted", func() bool { return stored(t, matches)[folder].Problem != "" })

	left := stored(t, matches)[folder]
	joinSure(t, matches, folder, 100)
	later := left.Changed.Add(importWait)
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1 (the join)", n)
	}
	now := stored(t, matches)[folder]
	if now.Problem != left.Problem || !now.Searched.Equal(left.Searched) {
		t.Errorf("searched anew: %q", now.Problem)
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootInbox], folder, "track 1.flac")); err != nil {
		t.Error(err)
	}
}

// leftIn checks that an import took files out of the inbox and left the
// others as they were.
func leftIn(t *testing.T, before, now map[string]string) {
	t.Helper()
	for path, sum := range now {
		if before[path] != sum {
			t.Errorf("%s changed in the inbox", path)
		}
	}
	if len(now) >= len(before) {
		t.Error("no file left the inbox")
	}
}

// notListed checks that the inbox page has no row for the folder.
func notListed(t *testing.T, a *app, folder string) {
	t.Helper()
	results, err := a.inbox.Results()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Folder == folder {
			t.Errorf("%s is still listed", folder)
		}
	}
}
