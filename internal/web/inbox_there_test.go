package web_test

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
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
	"kontor/internal/services/inbox"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// A folder whose release is in the library shows which album and both
// sounds side by side, in both languages; a folder without shows no table
// (E-10).
func TestInboxThere(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	flac := model.Audio{Codec: "flac", SampleRate: 96000, BitDepth: 24}
	row := func(n int) model.TrackRow {
		return model.TrackRow{Track: model.Track{Length: 3 * time.Minute, Audio: flac}, Name: "0" + string(rune('0'+n)) + ".flac", Number: n}
	}
	err = repos.NewAlbums(d).Put([]model.Entry{{
		Album:  model.Album{Folder: "Bo/[2001] Sea", ReleaseID: "rel-1", Tracks: 2, Expected: 3},
		Tracks: []model.TrackRow{row(1), row(2)},
	}})
	if err != nil {
		t.Fatal(err)
	}

	lossy := model.Sound{Tracks: 3, Codec: "mpeg", SampleRate: 44100, Bitrate: 192, Length: 12*time.Minute + 5*time.Second}
	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Sea", Sound: lossy, Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Tracks: 3, Match: 97.5}}},
		{Folder: "preview/Unsearched", Candidates: []model.Candidate{{ReleaseID: "rel-1", Title: "Sea", Artist: "Bo", Tracks: 3, Match: 97.5}}},
		{Folder: "preview/Fresh", Sound: lossy, Candidates: []model.Candidate{{ReleaseID: "rel-9", Title: "Fresh", Artist: "Bo", Tracks: 3, Match: 97.5}}},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	for lang, want := range map[string][]string{
		"de": {"Schon in der Bibliothek: Bo/[2001] Sea", `<th scope="col">Bibliothek</th>`, `<th scope="col">Eingang</th>`, `<th scope="row">Titel</th>`,
			"<td>2 von 3</td>", "<td>3 von 3</td>", "<td>FLAC</td>", "<td>MP3</td>", "<td>96 kHz, 24 bit</td>", "<td>44,1 kHz, 192 kbit/s</td>", "<td>6:00</td>", "<td>12:05</td>"},
		"en": {"Already in the library: Bo/[2001] Sea", `<th scope="col">Library</th>`, `<th scope="col">Inbox</th>`, `<th scope="row">Tracks</th>`,
			"<td>2 of 3</td>", "<td>3 of 3</td>", "<td>96 kHz, 24 bit</td>", "<td>44.1 kHz, 192 kbit/s</td>"},
	} {
		_, body := get(t, server, "/eingang", lang)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: %q missing:\n%s", lang, w, body)
			}
		}
		if n := strings.Count(body, "<tbody><tr><th scope=\"row\">"); n != 1 {
			t.Errorf("%s: %d tables, want 1 (preview/Unsearched has the line only, preview/Fresh nothing)", lang, n)
		}
		if n := strings.Count(body, " Bo/[2001] Sea</p>"); n != 2 {
			t.Errorf("%s: %d lines of the album, want 2 (with and without sound)", lang, n)
		}
	}
}

// The replace button is in the block of the album that is there already,
// only when a preview may be asked; it is refused from another site, with
// the read-only switch on, and without an album to replace (E-10).
func TestInboxReplace(t *testing.T) {
	server, in, _, _ := replaceWorld(t)

	button := `name="replace" value="` + replaceHome + `"`
	form := url.Values{"folder": {"preview/Sea"}, "release": {replaceRelease}, "replace": {replaceHome}}
	if _, body := get(t, server, "/eingang", "de"); strings.Contains(body, button) {
		t.Errorf("a replace button while the read-only switch is on:\n%s", body)
	}
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("replace with the read-only switch on: %d, want 409", got)
	}

	watching(t, in)
	for lang, want := range map[string]string{"de": "Ersetzen (Vorschau)", "en": "Replace (preview)"} {
		_, body := get(t, server, "/eingang", lang)
		if n := strings.Count(body, button); n != 1 || !strings.Contains(body, want) {
			t.Errorf("%s: %d buttons %q, want 1 (only preview/Sea has an album there):\n%s", lang, n, want, body)
		}
		if !strings.Contains(body, `name="release" value="`+replaceRelease+`"><input type="hidden" name="replace"`) {
			t.Errorf("%s: the button does not carry the release of the album:\n%s", lang, body)
		}
	}

	if got := post(t, server, "/eingang/vorschau", form, "cross-site"); got != http.StatusForbidden {
		t.Errorf("replace from another site: %d, want 403", got)
	}
	form.Set("folder", "preview/Fresh")
	form.Set("release", replaceFresh)
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("replace without an album there: %d, want 409", got)
	}
	form.Set("folder", "preview/Sea")
	form.Set("release", "")
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusBadRequest {
		t.Errorf("replace without a release: %d, want 400", got)
	}
}

const (
	replaceRelease = "11111111-2222-3333-4444-555555555555"
	replaceFresh   = "99999999-2222-3333-4444-555555555555"
	replaceHome    = "Bo/[2001] Sea"
)

// replaceWorld is a library with an album, and two folders in the inbox:
// preview/Sea with its release, preview/Fresh with another.
func replaceWorld(t *testing.T) (*httptest.Server, *inbox.Service, *sql.DB, files.Folders) {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })

	err = repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: replaceHome, ReleaseID: replaceRelease, Tracks: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	matches := repos.NewMatches(d)
	for _, f := range []model.Found{
		{Folder: "preview/Sea", Existing: replaceHome, Candidates: []model.Candidate{{ReleaseID: replaceRelease, Title: "Sea", Artist: "Bo", Match: 97.5}}},
		{Folder: "preview/Fresh", Candidates: []model.Candidate{{ReleaseID: replaceFresh, Title: "Fresh", Artist: "Bo", Match: 97.5}}},
	} {
		if err := matches.Set(f); err != nil {
			t.Fatal(err)
		}
	}
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "preview/Sea", ".flac", 2)
	testkit.Album(t, folders, "preview/Fresh", ".flac", 2)
	for _, name := range []string{"track 1.flac", "track 2.flac"} {
		testkit.Audio(t, filepath.Join(folders[model.RootLibrary], replaceHome, name), model.Tags{"ALBUM": {"Sea"}})
	}
	server, in := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)
	return server, in, d, folders
}

// replacePreview stores what the background run makes of the button to replace
// the album of replaceWorld; the page needs no MusicBrainz for it.
func replacePreview(t *testing.T, d *sql.DB, folders files.Folders) {
	t.Helper()
	changes := change.New(repos.NewChanges(d), repos.NewMark(d), apply.New(folders, apply.Writable), folders)
	var wishes []plan.Wish
	for _, name := range []string{"track 1.flac", "track 2.flac"} {
		place := model.Place{Root: model.RootInbox, Rel: "preview/Sea/" + name}
		sum, err := scan.SumAt(folders, place)
		if err != nil {
			t.Fatal(err)
		}
		wishes = append(wishes, plan.Wish{Track: model.Track{Place: place}, Sum: sum, Path: "New/[2020] Sea/" + name,
			Tags: model.Tags{model.TagReleaseID: {replaceRelease}}})
	}
	planned, err := plan.Import("Sea", wishes, nil, nil, model.ImagesKeep)
	if err != nil {
		t.Fatal(err)
	}
	library := model.Place{Root: model.RootLibrary, Rel: replaceHome}
	names, err := scan.Names(folders, library)
	if err != nil {
		t.Fatal(err)
	}
	var held []plan.Held
	for _, name := range names {
		sum, err := scan.SumAt(folders, model.Place{Root: model.RootLibrary, Rel: replaceHome + "/" + name})
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, plan.Held{Name: name, Sum: sum})
	}
	if planned, err = plan.Replace(planned, replaceHome, held, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := changes.Preview(planned, model.OriginOwner); err != nil {
		t.Fatal(err)
	}
}

// The preview of a replacement says the old album goes to the trash, in
// both languages (E-10).
func TestInboxReplacePlan(t *testing.T) {
	server, in, d, folders := replaceWorld(t)
	watching(t, in)

	replacePreview(t, d, folders)

	for lang, want := range map[string][]string{
		"de": {"Bo/[2001] Sea kommt in den Papierkorb", `in den Papierkorb: <code class="diff path-move">Bo/[2001] Sea/track 1.flac → <ins>Papierkorb/`},
		"en": {"Bo/[2001] Sea goes to the trash", `to the trash: <code class="diff path-move">Bo/[2001] Sea/track 1.flac → <ins>Trash/`},
	} {
		_, body := get(t, server, "/eingang", lang)
		for _, w := range want {
			if !strings.Contains(body, w) {
				t.Errorf("%s: %q missing:\n%s", lang, w, body)
			}
		}
	}
}

// An album with another album in a subfolder is not replaced: the ask is
// refused with 409 and says why (E-10).
func TestInboxReplaceNested(t *testing.T) {
	server, in, d, _ := replaceWorld(t)
	watching(t, in)
	err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: replaceHome + "/Bonus", ReleaseID: "bonus"}}})
	if err != nil {
		t.Fatal(err)
	}

	form := url.Values{"folder": {"preview/Sea"}, "release": {replaceRelease}, "replace": {replaceHome}}
	if got := post(t, server, "/eingang/vorschau", form, "same-origin"); got != http.StatusConflict {
		t.Errorf("replace of an album with an album below: %d, want 409", got)
	}
}
