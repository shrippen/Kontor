package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// gone says whether the search of a folder is no longer stored.
func gone(t *testing.T, matches *repos.Matches, folder string) func() bool {
	return func() bool {
		_, ok := stored(t, matches)[folder]
		return !ok
	}
}

// shelved returns the number of the newest change of that kind.
func shelved(t *testing.T, a *app) int64 {
	t.Helper()
	list, err := a.changes.List(100)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Kind == model.ChangeShelve {
			return c.ID
		}
	}
	t.Fatal("no change of kind shelve")
	return 0
}

// albumAt checks that the files of an album of two titles are in the inbox
// below there and not below elsewhere.
func albumAt(t *testing.T, folders map[model.Root]string, there, elsewhere string) {
	t.Helper()
	for _, name := range []string{"track 1.flac", "track 2.flac", "cover.jpg"} {
		if !onDisk(folders, model.RootInbox, there+"/"+name) || onDisk(folders, model.RootInbox, elsewhere+"/"+name) {
			t.Errorf("%s is not in %s alone", name, there)
		}
	}
}

func onDisk(folders map[model.Root]string, root model.Root, rel string) bool {
	_, err := os.Stat(filepath.Join(folders[root], rel))
	return err == nil
}

// A folder in preview is moved to bootleg: it is offered there as a
// bootleg, and its old preview can no longer be stored. The history shows
// the move and undo brings the folder back.
func TestShelveMoveToBootleg(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/one")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/one": 80})
	watching(t, a)
	if err := a.inbox.AskPreview("preview/one", testRelease, inbox.PreviewAdd, ""); err != nil {
		t.Fatal(err)
	}
	old := settled(t, a, "preview/one")
	library := testkit.Tree(t, folders[model.RootLibrary])

	if taken, skipped, err := a.inbox.AskMoves([]string{"preview/one"}, "bootleg"); err != nil || taken != 1 || skipped != 0 {
		t.Fatalf("move: taken %d, skipped %d, %v, want 1, 0, nil", taken, skipped, err)
	}
	waitFor(t, "the move", gone(t, matches, "preview/one"))
	albumAt(t, folders, "bootleg/one", "preview/one")
	if !onDisk(folders, model.RootInbox, "preview") {
		t.Error("the lane preview is gone")
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("the library changed: %v", got)
	}

	// The preview of the old place cannot be stored, not even once the
	// folder is searched again where it lies now.
	if err := a.inbox.AskStore("preview/one", old); !errors.Is(err, inbox.ErrNoFolder) {
		t.Errorf("store of the old preview: %v, want ErrNoFolder", err)
	}
	if err := a.inbox.Pass(context.Background(), time.Now().Add(2*time.Minute), inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	r := resultOf(t, a, "bootleg/one")
	if !r.Bootleg || !r.Askable || r.PlanID != 0 {
		t.Errorf("bootleg/one: bootleg %v, askable %v, plan %d, want a bootleg to preview", r.Bootleg, r.Askable, r.PlanID)
	}
	if err := a.inbox.AskStore("preview/one", old); !errors.Is(err, inbox.ErrNoFolder) {
		t.Errorf("store of the old preview after the search: %v, want ErrNoFolder", err)
	}

	id := shelved(t, a)
	if out := kontor(t, "changes"); !strings.Contains(out, "shelve") {
		t.Errorf("the history does not show the move:\n%s", out)
	}
	kontor(t, "undo", fmt.Sprint(id))
	albumAt(t, folders, "preview/one", "bootleg/one")
}

// An imported folder is deleted: it lies in the trash, the library keeps
// the album, and undo brings the folder back.
func TestShelveTrashStored(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/sure")
	searchAll(t, a)
	imported(t, a, matches)
	importsShown(t, a, map[string]model.ChangeState{"auto/sure": model.StateApplied})
	library := testkit.Tree(t, folders[model.RootLibrary])
	watching(t, a)

	if taken, skipped, err := a.inbox.AskTrash([]string{"auto/sure"}); err != nil || taken != 1 || skipped != 0 {
		t.Fatalf("trash: taken %d, skipped %d, %v, want 1, 0, nil", taken, skipped, err)
	}
	waitFor(t, "the trash", gone(t, matches, "auto/sure"))
	if onDisk(folders, model.RootInbox, "auto/sure") || !onDisk(folders, model.RootInbox, "auto") {
		t.Error("the folder is still in the inbox, or its lane is gone")
	}
	for _, name := range []string{"track 1.flac", "track 2.flac", "cover.jpg"} {
		found, err := filepath.Glob(filepath.Join(folders[model.RootTrash], "*-inbox", "auto", "sure", name))
		if err != nil || len(found) != 1 {
			t.Errorf("%s in the trash: %v %v", name, found, err)
		}
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("the library changed: %v", got)
	}

	kontor(t, "undo", fmt.Sprint(shelved(t, a)))
	if !onDisk(folders, model.RootInbox, "auto/sure/track 1.flac") {
		t.Error("the folder is not back after undo")
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("the library changed by undo: %v", got)
	}
}

// A folder whose import is running is not thrown away; a folder of the same
// name in the target lane stops the move and is shown as a problem.
func TestShelveNotNow(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/busy", "preview/twin", "bootleg/twin", "preview/free")
	searchAll(t, a)
	// The database does not know the namesake: the move is queued, and fails
	// on the disk.
	if err := matches.Drop([]string{"bootleg/twin"}); err != nil {
		t.Fatal(err)
	}
	watching(t, a)

	// An import of preview/busy that a crash left running.
	busy := model.Change{Kind: model.ChangeImport, State: model.StateRunning, Folder: "Gone/Busy", Created: time.Now(), Steps: []model.Step{
		{Kind: model.StepCopy, From: model.Place{Root: model.RootInbox, Rel: "preview/busy/missing.flac"}, To: model.Place{Root: model.RootLibrary, Rel: "Gone/Busy/1.flac"}},
	}}
	if _, err := repos.NewChanges(a.db).Add(busy); err != nil {
		t.Fatal(err)
	}

	// The trash is refused for it at once; the ask of the others tells
	// that nothing was done to it.
	if taken, skipped, err := a.inbox.AskTrash([]string{"preview/busy"}); err != nil || taken != 0 || skipped != 1 {
		t.Fatalf("trash: taken %d, skipped %d, %v, want 0, 1, nil", taken, skipped, err)
	}
	if taken, skipped, err := a.inbox.AskMoves([]string{"preview/twin", "preview/free"}, "bootleg"); err != nil || taken != 2 || skipped != 0 {
		t.Fatalf("move: taken %d, skipped %d, %v, want 2, 0, nil", taken, skipped, err)
	}
	waitFor(t, "the free folder", gone(t, matches, "preview/free"))

	if !onDisk(folders, model.RootInbox, "preview/busy/track 1.flac") {
		t.Error("a folder being imported was moved")
	}
	if !onDisk(folders, model.RootInbox, "preview/twin/track 1.flac") {
		t.Error("a folder was moved onto its namesake")
	}
	if p := stored(t, matches)["preview/twin"].Problem; !strings.Contains(p, "exists already") {
		t.Errorf("problem of the twin: %q", p)
	}
}

// imported imports auto/sure as an older Kontor did, which left the folder
// in the inbox, and returns the number of that import.
func imported(t *testing.T, a *app, matches *repos.Matches) int64 {
	t.Helper()
	makeSure(t, matches, map[string]float64{"auto/sure": 100})
	p, err := a.inbox.Preview(context.Background(), "auto/sure", testRelease, model.OriginAuto)
	if err != nil {
		t.Fatal(err)
	}
	log := repos.NewChanges(a.db)
	old, err := log.Full(p.Change.ID)
	if err != nil {
		t.Fatal(err)
	}
	old.Steps = slices.DeleteFunc(old.Steps, plan.Clearing)
	old.State = model.StateRunning
	if _, err := log.Add(old); err != nil {
		t.Fatal(err)
	}
	if err := a.changes.Repair(); err != nil {
		t.Fatal(err)
	}
	id, state, err := a.changes.Tried("auto/sure")
	if err != nil || id == 0 || state != model.StateApplied {
		t.Fatalf("tried %d %s %v", id, state, err)
	}
	return id
}

// A folder with an import keeps its place: moving it is skipped, so its
// import stays on record and no second one can start.
func TestShelveImportedStaysPut(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/sure", "preview/free")
	searchAll(t, a)
	imported(t, a, matches)
	watching(t, a)

	if taken, skipped, err := a.inbox.AskMoves([]string{"auto/sure", "preview/free"}, "bootleg"); err != nil || taken != 1 || skipped != 1 {
		t.Fatalf("move: taken %d, skipped %d, %v, want 1, 1, nil", taken, skipped, err)
	}
	waitFor(t, "the free folder", gone(t, matches, "preview/free"))
	if !onDisk(folders, model.RootInbox, "auto/sure/track 1.flac") || onDisk(folders, model.RootInbox, "bootleg/sure") {
		t.Error("an imported folder was moved")
	}
	if r := resultOf(t, a, "auto/sure"); r.Import != model.StateApplied {
		t.Errorf("import shown %q, want applied", r.Import)
	}
}

// Only the trash takes an imported folder, and undo gives it back its old
// place and its old record.
func TestShelveImportedTrashUndo(t *testing.T) {
	a, _, matches := autoApp(t, "auto/sure")
	searchAll(t, a)
	was := imported(t, a, matches)
	watching(t, a)

	if taken, _, err := a.inbox.AskTrash([]string{"auto/sure"}); err != nil || taken != 1 {
		t.Fatalf("trash: taken %d, %v", taken, err)
	}
	waitFor(t, "the trash", gone(t, matches, "auto/sure"))
	kontor(t, "undo", fmt.Sprint(shelved(t, a)))
	if id, state, err := a.changes.Tried("auto/sure"); err != nil || id != was || state != model.StateApplied {
		t.Errorf("tried after undo: %d %s %v, want %d applied", id, state, err, was)
	}
}

// An import counts only while its folder lies where it was imported from.
// A folder put in the place of a thrown away, imported one is another
// album: it is offered anew and imported at its match.
func TestShelveTakenPlaceIsNew(t *testing.T) {
	a, _, matches := autoApp(t, "auto/sure", "preview/sure")
	searchAll(t, a)
	was := imported(t, a, matches)
	watching(t, a)

	if taken, _, err := a.inbox.AskTrash([]string{"auto/sure"}); err != nil || taken != 1 {
		t.Fatalf("trash: taken %d, %v", taken, err)
	}
	waitFor(t, "the trash", gone(t, matches, "auto/sure"))
	// The library folder of the first album is free for the second.
	if _, err := a.changes.Undo(was); err != nil {
		t.Fatal(err)
	}

	if taken, _, err := a.inbox.AskMoves([]string{"preview/sure"}, "auto"); err != nil || taken != 1 {
		t.Fatalf("move: taken %d, %v", taken, err)
	}
	waitFor(t, "the move", gone(t, matches, "preview/sure"))
	later := time.Now().Add(2 * time.Minute)
	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	makeSure(t, matches, map[string]float64{"auto/sure": 100})
	// The trash names its folders by the second: the import of the second
	// album clears its tracks to where those of the first one went.
	nextSecond()

	if r := resultOf(t, a, "auto/sure"); r.Import != "" || !r.Askable {
		t.Errorf("auto/sure: import %q, askable %v, want a new album", r.Import, r.Askable)
	}
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := done(t, a); n != 1 {
		t.Errorf("%d imports applied, want 1: the new album at its match", n)
	}
}

// nextSecond waits until the clock shows another second.
func nextSecond() { time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second))) }

// An import that was taken back stands for nothing: its folder is moved
// like any other.
func TestShelveUndoneImportMoves(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/sure")
	searchAll(t, a)
	was := imported(t, a, matches)
	if _, err := a.changes.Undo(was); err != nil {
		t.Fatal(err)
	}
	watching(t, a)

	if taken, skipped, err := a.inbox.AskMoves([]string{"auto/sure"}, "preview"); err != nil || taken != 1 || skipped != 0 {
		t.Fatalf("move: taken %d, skipped %d, %v, want 1, 0, nil", taken, skipped, err)
	}
	waitFor(t, "the move", gone(t, matches, "auto/sure"))
	if !onDisk(folders, model.RootInbox, "preview/sure/track 1.flac") {
		t.Error("the folder was not moved")
	}
}
