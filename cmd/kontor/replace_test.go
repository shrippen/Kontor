package main

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/checks"
	"kontor/internal/files"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/inbox"
	"kontor/internal/services/prepare"
	"kontor/internal/testkit"
)

const oldHome = "Else/Where"

// oldAlbum puts an album of the release into the library and the
// catalogue: two tracks, a cover and a file nobody knows. It returns what
// every file holds.
func oldAlbum(t *testing.T, a *app, folders files.Folders, release string) map[string]string {
	t.Helper()
	return oldAlbumAt(t, a, folders, oldHome, release)
}

// oldAlbumAt is oldAlbum in another folder.
func oldAlbumAt(t *testing.T, a *app, folders files.Folders, home, release string) map[string]string {
	t.Helper()
	dir := filepath.Join(folders[model.RootLibrary], home)
	for _, name := range []string{"a.flac", "b.flac"} {
		testkit.Audio(t, filepath.Join(dir, name), model.Tags{"ALBUM": {"Old"}, "TITLE": {name}})
	}
	for _, name := range []string{"cover.jpg", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("old "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: home})
	if err != nil {
		t.Fatal(err)
	}
	entry := checks.Entry(found)
	entry.Album.ReleaseID = release
	if err := repos.NewAlbums(a.db).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	return testkit.Tree(t, dir)
}

// inCatalogue says whether the catalogue has an album in the folder.
func inCatalogue(t *testing.T, a *app, folder string) bool {
	t.Helper()
	_, err := repos.NewAlbums(a.db).Get(folder)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	return err == nil
}

// Preview, store and undo of a replacement: the album in the library goes
// to the trash in the same change as the new one comes in; "kontor undo"
// brings it back byte for byte (E-10).
func TestReplaceEndToEnd(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)

	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewReplace, oldHome); !errors.Is(err, prepare.ErrNoThere) {
		t.Errorf("replace with no album in the library: %v, want ErrNoThere", err)
	}

	old := oldAlbum(t, a, folders, testRelease)
	library := testkit.Tree(t, folders[model.RootLibrary])
	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewReplace, oldHome); err != nil {
		t.Fatal(err)
	}
	id := planned(t, a, "preview/new album", 0)
	if !maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) {
		t.Error("a preview changed the library")
	}

	replacePlanned(t, a, id, len(old)-1)

	if err := a.inbox.AskStore("preview/new album", id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return done(t, a) == 1 })
	stored, err := a.changes.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	if !inCatalogue(t, a, stored.Folder) || inCatalogue(t, a, oldHome) {
		t.Errorf("catalogue after storing: new %v, old %v", inCatalogue(t, a, stored.Folder), inCatalogue(t, a, oldHome))
	}
	if _, err := os.Stat(filepath.Join(folders[model.RootLibrary], oldHome)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the old folder is still there: %v", err)
	}
	if got := trashed2(t, folders); got != len(old)-1 {
		t.Errorf("%d files of the old album in the trash, want %d", got, len(old)-1)
	}

	out := kontor(t, "undo", fmt.Sprint(id))
	if !strings.Contains(out, "taken back") {
		t.Errorf("undo said %q", out)
	}
	if got := testkit.Tree(t, filepath.Join(folders[model.RootLibrary], oldHome)); !maps.Equal(got, old) {
		t.Errorf("the old album differs after undo: %v", got)
	}
	if !inCatalogue(t, a, oldHome) || inCatalogue(t, a, stored.Folder) {
		t.Errorf("catalogue after undo: old %v, new %v", inCatalogue(t, a, oldHome), inCatalogue(t, a, stored.Folder))
	}
}

// replacePlanned checks what the inbox page and the log show of a
// preview that puts the files of the old album in the trash.
func replacePlanned(t *testing.T, a *app, id int64, files int) {
	t.Helper()
	r := resultOf(t, a, "preview/new album")
	trashed := 0
	for _, step := range r.Plan {
		if step.Trashes {
			trashed++
		}
	}
	if r.Replaces != oldHome || r.There == nil || r.There.Folder != oldHome || r.There.Release != testRelease || trashed != files {
		t.Errorf("results: replaces %q, there %+v, %d files to the trash, want %q and %d", r.Replaces, r.There, trashed, oldHome, files)
	}
	if got, _ := a.changes.Get(id); got.Replaces != oldHome || got.Folder == oldHome {
		t.Errorf("change %d: folder %q replaces %q", id, got.Folder, got.Replaces)
	}
}

// trashed2 counts the files below the folders of the trash that a
// replacement made.
func trashed2(t *testing.T, folders files.Folders) (n int) {
	t.Helper()
	err := filepath.WalkDir(folders[model.RootTrash], func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.Contains(path, "-replaced") {
			n++
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The command line plans a replacement too, and shows what goes to the
// trash.
func TestPreviewReplaceCommand(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	old := oldAlbum(t, a, folders, testRelease)
	library := testkit.Tree(t, folders[model.RootLibrary])

	var out bytes.Buffer
	if err := a.do(context.Background(), &out, "preview", []string{"--replace", "preview/new album", testRelease}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "replaces "+oldHome) || strings.Count(out.String(), "to trash:") != 4 {
		t.Errorf("preview said:\n%s", &out)
	}
	list, err := a.changes.List(10)
	if err != nil || len(list) != 1 {
		t.Fatalf("%d changes %v", len(list), err)
	}
	if got, _ := a.changes.Get(list[0].ID); got.Replaces != oldHome {
		t.Errorf("replaces %q", got.Replaces)
	}

	// What is applied can be taken back, byte for byte.
	if err := a.changes.Apply(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.changes.Undo(list[0].ID); err != nil {
		t.Fatal(err)
	}
	if got := testkit.Tree(t, folders[model.RootLibrary]); !maps.Equal(got, library) {
		t.Errorf("the library differs after undo: %v", got)
	}
	if got := testkit.Tree(t, filepath.Join(folders[model.RootLibrary], oldHome)); !maps.Equal(got, old) {
		t.Errorf("the old album differs after undo: %v", got)
	}

	// Without the flag the album stays where it is.
	out.Reset()
	if err := a.do(context.Background(), &out, "preview", []string{"preview/new album", testRelease}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "replaces") {
		t.Errorf("a plain preview replaces:\n%s", &out)
	}
}

// auto never puts an album of the library in the trash: it waits for the
// owner (E-10).
func TestAutoNeverReplaces(t *testing.T) {
	a, folders, matches := autoApp(t, "auto/new album")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/new album": 100})
	oldAlbum(t, a, folders, sureRelease)
	library, trash := testkit.Tree(t, folders[model.RootLibrary]), testkit.Tree(t, folders[model.RootTrash])

	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports, want 0", n)
	}
	if !maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) || !maps.Equal(testkit.Tree(t, folders[model.RootTrash]), trash) {
		t.Error("auto moved files of the library")
	}
	list, err := a.changes.List(10)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range list {
		if c.Replaces != "" {
			t.Errorf("change %d replaces %q", c.ID, c.Replaces)
		}
	}
}

// An album with another album in a subfolder is not replaced: the preview
// is refused, and so is the ask (E-10).
func TestReplaceRefusesNested(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)
	oldAlbum(t, a, folders, testRelease)
	err := repos.NewAlbums(a.db).Put([]model.Entry{{Album: model.Album{Folder: oldHome + "/Bonus", ReleaseID: "bonus"}}})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", testRelease); !errors.Is(err, prepare.ErrNested) {
		t.Errorf("preview: %v, want ErrNested", err)
	}
	if err := a.inbox.AskPreview("preview/new album", testRelease, prepare.PreviewReplace, oldHome); !errors.Is(err, prepare.ErrNested) {
		t.Errorf("ask: %v, want ErrNested", err)
	}
	if list, err := a.changes.List(10); err != nil || len(list) != 0 {
		t.Errorf("%d changes %v, want none", len(list), err)
	}
}

// importTarget is the folder the test album comes in.
const importTarget = "Soundtracks/[2018] Night Ferry"

// The page names the album of the release, not the one that lies in the
// folder the import would take. The replacement puts the album the page
// names in the trash or fails; the other album is never touched (E-10).
func TestReplaceTakesPageAlbum(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	oldAlbum(t, a, folders, testRelease)
	foreign := filepath.Join(folders[model.RootLibrary], importTarget)
	testkit.Audio(t, filepath.Join(foreign, "x.flac"), model.Tags{"ALBUM": {"Foreign"}})
	found, err := scan.Here(folders, model.Place{Root: model.RootLibrary, Rel: importTarget})
	if err != nil {
		t.Fatal(err)
	}
	entry := checks.Entry(found)
	entry.Album.ReleaseID = "other-release"
	if err := repos.NewAlbums(a.db).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	if r := resultOf(t, a, "preview/new album"); r.There == nil || r.There.Folder != oldHome {
		t.Fatalf("the page names %+v, want %s", r.There, oldHome)
	}
	library := testkit.Tree(t, folders[model.RootLibrary])

	got, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", testRelease)
	if err == nil && got.Change.Replaces != oldHome {
		t.Errorf("replaces %q, the page names %q", got.Change.Replaces, oldHome)
	}
	if !errors.Is(err, change.ErrTaken) {
		t.Errorf("got %v, want ErrTaken: another album lies in the target folder", err)
	}
	if !maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) {
		t.Error("the library changed")
	}
}

// A new album that would come in below the album it replaces (or above it)
// cannot be taken back: refused when planned.
func TestReplaceRefusesInside(t *testing.T) {
	for name, home := range map[string]string{"target below the old": "Soundtracks", "old below the target": importTarget + "/CD1"} {
		a, folders, matches := autoApp(t, "preview/new album")
		searchAll(t, a)
		makeSure(t, matches, map[string]float64{"preview/new album": 80})
		oldAlbumAt(t, a, folders, home, testRelease)
		library := testkit.Tree(t, folders[model.RootLibrary])

		_, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", testRelease)
		if !errors.Is(err, prepare.ErrInside) {
			t.Errorf("%s: %v, want ErrInside", name, err)
		}
		if list, _ := a.changes.List(10); len(list) != 0 {
			t.Errorf("%s: %d changes stored", name, len(list))
		}
		if !maps.Equal(testkit.Tree(t, folders[model.RootLibrary]), library) {
			t.Errorf("%s: the library changed", name)
		}
	}
}

// A folder inside or around the old album says so; only a real album in a
// subfolder is named as such.
func TestReplaceInsideText(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	oldAlbumAt(t, a, folders, "Soundtracks", testRelease)

	_, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", testRelease)
	if err == nil || !strings.Contains(err.Error(), "inside or around") || strings.Contains(err.Error(), "subfolder") || errors.Is(err, prepare.ErrNested) {
		t.Errorf("got %v, want the text about inside or around", err)
	}
}

// The release of a replacement is the one the page names: none given
// means that one, another is refused and the answer names the first.
func TestReplaceRelease(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/new album")
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{"preview/new album": 80})
	watching(t, a)
	oldAlbum(t, a, folders, testRelease)

	_, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", freeRelease)
	if !errors.Is(err, prepare.ErrNoThere) || !strings.Contains(err.Error(), testRelease) {
		t.Errorf("another release: %v, want ErrNoThere naming %s", err, testRelease)
	}
	if err := a.inbox.AskPreview("preview/new album", freeRelease, prepare.PreviewReplace, oldHome); !errors.Is(err, prepare.ErrNoThere) {
		t.Errorf("ask with another release: %v, want ErrNoThere", err)
	}

	got, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", "")
	if err != nil {
		t.Fatal(err)
	}
	if ids := change.Wanted(got.Change)[model.TagReleaseID]; len(ids) != 1 || ids[0] != testRelease {
		t.Errorf("no release given: planned as %v, want %s", ids, testRelease)
	}
}

// A folder nobody searched yet says how it gets searched.
func TestReplaceNeedsSearch(t *testing.T) {
	a, folders, _ := autoApp(t, "preview/new album")
	oldAlbum(t, a, folders, testRelease)

	_, err := a.inbox.PreviewReplace(context.Background(), "preview/new album", testRelease)
	if err == nil || !strings.Contains(err.Error(), "kontor serve") {
		t.Errorf("got %v, want a hint to kontor serve", err)
	}
}

// A folder an undo brought back still says that the library has its album,
// which it can replace: brought back from the trash, and by the undo of a
// replacement.
func TestReplaceBroughtBack(t *testing.T) {
	const folder = "preview/new album"
	a, folders, matches := autoApp(t, folder)
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{folder: 80})
	oldAlbum(t, a, folders, testRelease)
	// An undo reads the album anew: the release is in its tags too.
	for _, name := range []string{"a.flac", "b.flac"} {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], oldHome, name),
			model.Tags{"ALBUM": {"Old"}, "TITLE": {name}, "MUSICBRAINZ_ALBUMID": {testRelease}})
	}
	watching(t, a)

	if taken, _, err := a.inbox.AskTrash([]string{folder}); err != nil || taken != 1 {
		t.Fatalf("trash: taken %d, %v", taken, err)
	}
	waitFor(t, "the trash", gone(t, matches, folder))
	kontor(t, "undo", fmt.Sprint(shelved(t, a)))
	id := replaceAgain(t, a, matches, folder, 0)

	if err := a.inbox.AskStore(folder, id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the import", func() bool { return done(t, a) == 1 })
	kontor(t, "undo", fmt.Sprint(id))
	replaceAgain(t, a, matches, folder, id)
}

// replaceAgain searches the folder anew, checks that its row names the
// album of the library, and returns the preview that replaces it, a newer
// one than before.
func replaceAgain(t *testing.T, a *app, matches *repos.Matches, folder string, before int64) int64 {
	t.Helper()
	searchAll(t, a)
	makeSure(t, matches, map[string]float64{folder: 80})
	if r := resultOf(t, a, folder); r.Import != model.StateUndone || r.There == nil || r.There.Folder != oldHome {
		t.Errorf("import %q, there %+v, want undone and %s", r.Import, r.There, oldHome)
	}

	if err := a.inbox.AskPreview(folder, testRelease, prepare.PreviewReplace, oldHome); err != nil {
		t.Fatalf("replace: %v", err)
	}
	return planned(t, a, folder, before)
}
