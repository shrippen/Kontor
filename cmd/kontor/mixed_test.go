package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/inbox"
	"kontor/internal/testkit"
)

// mixedFolder makes auto/mixed with two albums, searched and sure.
func mixedFolder(t *testing.T) (*app, *repos.Matches) {
	t.Helper()
	a, folders, matches := autoApp(t, "auto/mixed")
	second := filepath.Join(folders[model.RootInbox], "auto/mixed/track 2.flac")
	testkit.Audio(t, second, model.Tags{model.TagAlbum: {"other album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
		model.TagTitle: {"old title 2"}, model.TagTrack: {"2"}, model.TagDate: {"1999"}})
	return a, matches
}

// A folder whose files belong to two albums is not imported by auto, not
// even with a sure match: it waits, without a problem, and the page shows
// the albums and the best release (E-12).
func TestImportSureMixed(t *testing.T) {
	a, matches := mixedFolder(t)
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/mixed": 100})
	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a folder with two albums, want 0", n)
	}
	f := stored(t, matches)["auto/mixed"]
	if f.Problem.Any() || len(f.Albums) != 2 || len(f.Candidates) == 0 {
		t.Errorf("problem %q, albums %v, candidates %d: want no problem, two albums, the release kept", f.Problem, f.Albums, len(f.Candidates))
	}
}

// A search stored before the albums were kept has none: auto works them
// out from the files before it decides, and keeps them (E-12).
func TestImportSureMixedOld(t *testing.T) {
	a, matches := mixedFolder(t)
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/mixed": 100})
	if _, err := a.db.Exec("UPDATE matches SET albums = ''"); err != nil {
		t.Fatal(err)
	}
	if got := stored(t, matches)["auto/mixed"].Albums; got != nil {
		t.Fatalf("albums %v of an old row, want unknown", got)
	}
	for range 2 {
		if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
			t.Fatal(err)
		}
	}
	if n := carried(t, a); n != 0 {
		t.Errorf("%d imports of a mixed folder searched before, want 0", n)
	}
	if got := stored(t, matches)["auto/mixed"].Albums; len(got) != 2 {
		t.Errorf("albums %v, want the two kept", got)
	}
}

// A folder of one album is known as such: not searched again, imported.
func TestImportSureOneKnown(t *testing.T) {
	a, _, matches := autoApp(t, "auto/one")
	later := searchAll(t, a)
	makeSure(t, matches, map[string]float64{"auto/one": 100})
	if got := stored(t, matches)["auto/one"].Albums; len(got) != 1 {
		t.Fatalf("albums %v, want the one known", got)
	}
	if err := a.inbox.Pass(context.Background(), later, inbox.AlsoImport); err != nil {
		t.Fatal(err)
	}
	if n := carried(t, a); n != 1 {
		t.Errorf("%d imports, want 1", n)
	}
}

// A stored search without albums gets them from the files in a search
// pass, also while storing is off; the search itself stays as it was (E-12).
func TestRefreshKeepsAlbums(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/mixed")
	second := filepath.Join(folders[model.RootInbox], "preview/mixed/track 2.flac")
	testkit.Audio(t, second, model.Tags{model.TagAlbum: {"other album"}, model.TagAlbumArtist: {"Old Artist"}, model.TagArtist: {"Old Artist"},
		model.TagTitle: {"old title 2"}, model.TagTrack: {"2"}, model.TagDate: {"1999"}})
	later := searchAll(t, a)
	if _, err := a.db.Exec("UPDATE matches SET albums = ''"); err != nil {
		t.Fatal(err)
	}
	before := stored(t, matches)["preview/mixed"]

	if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
		t.Fatal(err)
	}
	after := stored(t, matches)["preview/mixed"]
	if len(after.Albums) != 2 || !after.Searched.Equal(before.Searched) || len(after.Candidates) != len(before.Candidates) {
		t.Errorf("albums %v, searched %v then %v: want two albums and the search as it was", after.Albums, before.Searched, after.Searched)
	}
}

// A folder whose search failed on its files has its albums not known (#206):
// later passes do not read it again for them (E-12).
func TestRefreshBrokenOnce(t *testing.T) {
	a, folders, matches := autoApp(t, "preview/broken")
	broken := filepath.Join(folders[model.RootInbox], "preview/broken/track 2.flac")
	if err := os.WriteFile(broken, []byte("not audio"), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	later := searchAll(t, a)
	for range 3 {
		if err := a.inbox.Pass(context.Background(), later, inbox.OnlySearch); err != nil {
			t.Fatal(err)
		}
	}
	if n := strings.Count(log.String(), "tell the albums"); n > 1 {
		t.Errorf("%d warnings, want at most 1:\n%s", n, log.String())
	}
	if got := stored(t, matches)["preview/broken"]; !got.Problem.Any() || got.Albums != nil {
		t.Errorf("problem %q, albums %v: want the problem and albums not known", got.Problem, got.Albums)
	}
}
