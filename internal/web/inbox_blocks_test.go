package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/testkit"
)

// The inbox lists music and books together, in blocks by whose turn it is, and
// the tabs, the blocks, the menu and the start page count the same (#165).
func TestInboxBlocks(t *testing.T) {
	a := newArrivals(t)
	matches := repos.NewMatches(a.db)
	for _, f := range []model.Found{
		{Folder: "preview/Fog", Candidates: []model.Candidate{{ReleaseID: "r1", Title: "Fog", Artist: "Bo", Tracks: 1, Match: 97}}},
		{Folder: "preview/Sea"},
	} {
		testkit.Album(t, a.music, f.Folder, ".flac", 1)
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	a.serve(t)

	_, page := get(t, a.server, "/eingang", "de")
	rows := strings.Count(page, `<li class="hint-card is-row"`)
	a.page(t, "/eingang", fmt.Sprintf("Alle %d</a>", rows), "Musik 2</a>", fmt.Sprintf("Hörbücher %d</a>", rows-2), `id="deins"`, "So arbeitet der Eingang")
	a.page(t, "/", fmt.Sprintf(`<span>Eingang <span class="count">%d</span></span>`, rows))

	// A tab lists its kind alone, the counts stay.
	_, music := get(t, a.server, "/eingang?art=musik", "de")
	if got := strings.Count(music, `<li class="hint-card is-row"`); got != 2 || strings.Contains(music, "/eingang/hoerbuch?") {
		t.Errorf("music: %d rows, or a book:\n%s", got, music)
	}
	a.page(t, "/eingang?art=hoerbuecher", fmt.Sprintf("Alle %d</a>", rows), "/eingang/hoerbuch?")
}

// A full inbox is as fast to list as any page.
func TestSpeedInbox(t *testing.T) {
	skipRaced(t)
	a := newArrivals(t)
	matches := repos.NewMatches(a.db)
	for i := range 500 {
		folder := fmt.Sprintf("preview/Album %03d", i)
		if err := os.MkdirAll(filepath.Join(a.music[model.RootInbox], folder), 0o755); err != nil {
			t.Fatal(err)
		}
		f := model.Found{Folder: folder, Searched: time.Now(), Candidates: []model.Candidate{{ReleaseID: "r", Title: folder, Artist: "Bo", Match: 90}}}
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	// Rows like the one book's, without files: the page reads none.
	_, err := a.db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 200)
		INSERT INTO waiting_books (folder, library, entry, problem)
		SELECT printf('auto/Audiobooks/Book %03d', i), library, entry, problem FROM n, waiting_books WHERE folder = ?`, fogArrival)
	if err != nil {
		t.Fatal(err)
	}
	a.serve(t)

	a.page(t, "/eingang", "Album 499", "Book 200")
	timed(t, a.server, "/eingang")
}

// A row names its folder only if it is needed to tell what it is.
func TestInboxRowNames(t *testing.T) {
	a := newArrivals(t)
	matches := repos.NewMatches(a.db)
	for _, folder := range []string{"preview/Fog", "auto/Fog", "preview/Sea"} {
		testkit.Album(t, a.music, folder, ".flac", 1)
		if err := matches.Set(model.Found{Folder: folder, Candidates: []model.Candidate{{ReleaseID: "r", Title: "X", Artist: "Bo", Match: 97}}}); err != nil {
			t.Fatal(err)
		}
	}
	a.serve(t)

	_, page := get(t, a.server, "/eingang?art=musik", "de")
	for want, n := range map[string]int{
		`<span class="title">Fog</span>`: 2,
		`<code>preview</code> X`:         1,
		`<code>auto</code> X`:            1,
		`<span class="meta">X – Bo`:      1, // Sea has its title to itself
		`Weitere:`:                       0,
	} {
		if got := strings.Count(page, want); got != n {
			t.Errorf("%q %d times, want %d:\n%s", want, got, n, page)
		}
	}
}

// The one button for all is checked by the server too: a folder with a warning
// is skipped, unless the owner ticked it.
func TestInboxStoreClean(t *testing.T) {
	// Of preview: the button for all takes nothing of bootleg.
	server, d, _, picks := storeWorld(t, []previewed{
		{"preview/A", "11111111-1111-1111-1111-111111111111", "A", "Bo/A"},
		{"preview/B", "22222222-2222-2222-2222-222222222222", "B", "Bo/B"},
	})
	matches := repos.NewMatches(d)
	all, err := matches.All()
	if err != nil {
		t.Fatal(err)
	}
	cut := all["preview/B"]
	cut.Damaged = []model.Damaged{{File: "01.flac", What: model.Cut}}
	if err := matches.Set(cut); err != nil {
		t.Fatal(err)
	}

	// As if the page had been shown before the damage was found.
	status, where := postLocation(t, server, manyStore, url.Values{"pick": picks, "nur": {"warnlos"}})
	if status != http.StatusSeeOther || where != "/eingang?angenommen=1&uebersprungen=1" {
		t.Errorf("store all: %d to %q, want the damaged one skipped", status, where)
	}
}

// Each field folded away opens its fold when it is what is wrong.
func TestArrivalFoldOpens(t *testing.T) {
	for name, set := range map[string]map[string]string{
		"a part of no series": {"reihe": "", "teil": "2"},
		"a number twice":      {"reihe": "Weather #2", "teil": "3"},
		"a bad ASIN":          {"asin": "B1"},
	} {
		a := newArrivals(t)
		a.serve(t)
		form := a.window(t)
		for field, value := range set {
			form.Set(field, value)
		}
		status, body := postBody(t, a.server, "/eingang/hoerbuch/vorschau", form)
		if !strings.Contains(body, `<details class="fold" open><summary>Reihe, Teil`) {
			t.Errorf("%s: %d, the fold is shut", name, status)
		}
	}
}
