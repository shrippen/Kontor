package web_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/db"
	"kontor/internal/files"
	"kontor/internal/files/apply"
	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/change"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// previewed is one folder of the music with a current preview, made as the
// background run would, without MusicBrainz.
type previewed struct{ folder, release, title, into string }

// storeWorld is an inbox of previewed folders.
func storeWorld(t *testing.T, all []previewed) (*httptest.Server, *sql.DB, files.Folders, []string) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	folders := testkit.Folders(t)
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	watching(t, in)

	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	var picks []string
	for _, p := range all {
		testkit.Album(t, folders, p.folder, ".flac", 1)
		f := model.Found{Folder: p.folder, Searched: time.Now().Add(-time.Minute), Tries: 1, Damaged: []model.Damaged{}, Albums: []model.Group{},
			Candidates: []model.Candidate{{ReleaseID: p.release, Title: p.title, Artist: "Bo", Tracks: 1, Match: 99}}}
		// What the folder holds, as a search would have it.
		lists, _, err := scan.List(t.Context(), folders, model.RootInbox)
		if err != nil {
			t.Fatal(err)
		}
		files := lists[p.folder]
		for _, one := range files {
			f.Files, f.Bytes = f.Files+1, f.Bytes+one.Size
			if one.Touched.After(f.Changed) {
				f.Changed = one.Touched
			}
		}
		if err := repos.NewMatches(d).Set(f); err != nil {
			t.Fatal(err)
		}

		name := files[slices.IndexFunc(files, func(f model.File) bool { return filepath.Ext(f.Name) == ".flac" })].Name
		place := model.Place{Root: model.RootInbox, Rel: p.folder + "/" + name}
		sum, err := scan.SumAt(folders, place)
		if err != nil {
			t.Fatal(err)
		}
		tags := model.Tags{model.TagReleaseID: {p.release}, model.TagAlbum: {p.title}, model.TagAlbumArtist: {"Bo"}}
		planned, err := plan.Import(p.title, []plan.Wish{{Track: model.Track{Place: place}, Sum: sum, Path: p.into + "/" + name, Tags: tags}}, nil, nil, model.ImagesKeep)
		if err != nil {
			t.Fatal(err)
		}
		made, err := changes.Preview(plan.Clear(planned, p.folder, time.Now()), model.OriginOwner)
		if err != nil {
			t.Fatal(err)
		}
		picks = append(picks, fmt.Sprintf("%d:%s", made.ID, p.folder))
	}
	return server, d, folders, picks
}

// stored waits until n albums lie in the library.
func stored(t *testing.T, folders files.Folders, pattern string, n int) []string {
	t.Helper()
	var got []string
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		var err error
		if got, err = filepath.Glob(filepath.Join(folders[model.RootLibrary], pattern)); err != nil {
			t.Fatal(err)
		}
		if len(got) >= n {
			return got
		}
	}
	t.Fatalf("%d albums stored, want %d", len(got), n)
	return nil
}

// Two editions of one album: neither is in the library, so neither row warns.
// The one order stores the first, sees the second is there now and leaves it.
func TestInboxStoreAllTwice(t *testing.T) {
	server, _, folders, picks := storeWorld(t, []previewed{
		{"preview/Sea 2001", "11111111-1111-1111-1111-111111111111", "Sea", "Bo/[2001] Sea"},
		{"preview/Sea 2011", "22222222-2222-2222-2222-222222222222", "Sea", "Bo/[2011] Sea"},
	})
	status, where := postLocation(t, server, manyStore, url.Values{"pick": picks, "nur": {"warnlos"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=2&uebersprungen=0" {
		t.Fatalf("%d to %q", status, where)
	}
	stored(t, folders, "Bo/*Sea", 1)

	var body string
	for deadline := time.Now().Add(pageWait); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, body = get(t, server, "/eingang", "de"); strings.Contains(body, "Nicht eingelagert") {
			break
		}
	}
	if !strings.Contains(body, "Nicht eingelagert, weil inzwischen etwas dagegen spricht: <code>preview/Sea 2011</code>") || !strings.Contains(body, ">doppelt</span>") {
		t.Errorf("the second is not named or does not warn:\n%s", body)
	}
	if got, _ := filepath.Glob(filepath.Join(folders[model.RootLibrary], "Bo/*Sea")); len(got) != 1 {
		t.Errorf("in the library: %v", got)
	}
}

// One order takes as many albums as the button says.
func TestInboxStoreAllMany(t *testing.T) {
	var all []previewed
	for i := range 20 {
		name := fmt.Sprintf("Album %02d", i)
		all = append(all, previewed{"preview/" + name, fmt.Sprintf("%08d-1111-1111-1111-111111111111", i), name, "Bo/" + name})
	}
	server, _, folders, picks := storeWorld(t, all)
	a := arrivals{server: server}
	// The first pages ask to check the library before anything is ready.
	for deadline := time.Now().Add(pageWait); ; time.Sleep(10 * time.Millisecond) {
		_, body := get(t, server, "/eingang", "de")
		if strings.Contains(body, "Alben einlagern (20)") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no button for all 20:\n%s", body)
		}
	}

	// Only what the button named is stored.
	status, where := postLocation(t, server, manyStore, url.Values{"pick": picks[:19], "nur": {"warnlos"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=19&uebersprungen=0" {
		t.Fatalf("%d to %q", status, where)
	}
	stored(t, folders, "Bo/*", 19)
	a.page(t, "/eingang", `data-item="preview/Album 19"`)
}

// The ticked ones are still one job each, and the queue takes only so many:
// the page says why some are missing and what to do.
func TestInboxQueueFullSays(t *testing.T) {
	server, _, _, _ := storeWorld(t, nil)
	for lang, want := range map[string]string{"de": "Die Warteschlange fasst 16 Aufträge", "en": "The queue holds 16 requests"} {
		if _, body := get(t, server, "/eingang?angenommen=17&uebersprungen=13", lang); !strings.Contains(body, want) {
			t.Errorf("%s: no %q", lang, want)
		}
		if _, body := get(t, server, "/eingang?angenommen=2&uebersprungen=0", lang); strings.Contains(body, want) {
			t.Errorf("%s: %q though nothing was skipped", lang, want)
		}
	}
}

// An album that fails stays with its reason and is named; the others go on, as
// in a pass.
func TestInboxStoreAllFails(t *testing.T) {
	server, _, folders, picks := storeWorld(t, []previewed{
		{"preview/A", "11111111-1111-1111-1111-111111111111", "A", "Bo/A"},
		{"preview/B", "22222222-2222-2222-2222-222222222222", "B", "Bo/B"},
		{"preview/C", "33333333-3333-3333-3333-333333333333", "C", "Bo/C"},
	})
	// A folder the catalogue does not know lies where B would go.
	testkit.Album(t, files.Folders{model.RootInbox: folders[model.RootLibrary]}, "Bo/B", ".flac", 1)

	status, where := postLocation(t, server, manyStore, url.Values{"pick": picks, "nur": {"warnlos"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=3&uebersprungen=0" {
		t.Fatalf("%d to %q", status, where)
	}
	stored(t, folders, "Bo/[AC]", 2)
	for deadline := time.Now().Add(pageWait); ; time.Sleep(10 * time.Millisecond) {
		_, body := get(t, server, "/eingang", "de")
		if strings.Contains(body, "dagegen spricht: <code>preview/B</code>") && strings.Contains(body, "Ziel belegt") {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("B is not named or does not say why:\n%s", body)
		}
	}
}
