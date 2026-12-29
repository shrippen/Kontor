package web_test

import (
	"context"
	"database/sql"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/plan"
	"kontor/internal/repos"
	"kontor/internal/services/jobs"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const noUndoNow = "Zurücknehmen geht nicht, solange nur gelesen wird."

// Read-only the undo buttons are missing: each page that would have them says
// why, once.
func TestReadOnlyHistory(t *testing.T) {
	const album = "/album/Ann/Fog?reiter=verlauf"
	var change string
	applied := func() *sql.DB {
		d := testkit.Database(t)
		id, err := repos.NewChanges(d).Add(model.Change{Kind: model.ChangeEdit, Title: "Fog", Folder: "Ann/Fog", State: model.StateApplied})
		if err != nil {
			t.Fatal(err)
		}
		change = "/verlauf/" + strconv.FormatInt(id, 10)
		if err := repos.NewAlbums(d).Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog"}}}); err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := applied()

	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	for _, path := range []string{"/verlauf", change, album} {
		if _, body := get(t, server, path, "de"); strings.Count(body, noUndoNow) != 1 {
			t.Errorf("%s: no reason:\n%s", path, body)
		}
	}

	written := historyOn(t, applied())
	for _, path := range []string{"/verlauf", change, album} {
		if _, body := get(t, written, path, "de"); strings.Contains(body, noUndoNow) {
			t.Errorf("%s: a reason while writing", path)
		}
	}
}

// Read-only the inbox has no buttons to store, and says why outside of the fold.
func TestReadOnlyInbox(t *testing.T) {
	d := testkit.Database(t)
	if err := repos.NewMatches(d).Set(model.Found{Folder: "preview/Fog", Searched: time.Now()}); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	if _, body := get(t, server, "/eingang", "de"); !strings.Contains(open(body), "Es wird nichts eingelagert.") {
		t.Errorf("no reason:\n%s", body)
	}
}

// Read-only no question asks about moving originals: it is refused at once.
func TestReadOnlyNoQuestion(t *testing.T) {
	s := originalsPages(t, waitingDecoder{}, readOnly, nil)
	s.stored(t, "Fog", time.Hour, 0, model.CheckPassed)
	form := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Author Fog/Fog"}}
	if status := post(t, s.server, retirePage, form, ""); status != 409 {
		t.Errorf("one: %d", status)
	}
	pick := url.Values{"name": {"Fog"}, "bibliothek": {shelfName}, "ordner": {"Author Fog/Fog"}}.Encode()
	code, to := postLocation(t, s.server, pickAction, url.Values{"buch": {pick}})
	if code != 303 || !strings.Contains(to, "grund=readonly") {
		t.Errorf("many: %d %q", code, to)
	}
}

// Buttons of the maintenance that are left out say why.
func TestReadOnlyUpkeep(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	folders := testkit.Folders(t)
	testkit.Audio(t, folders[model.RootLibrary]+"/Ann/Fog/01.flac", model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}})
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	albumCareOf(t, d, lib, folders).UseMeter(even{}, -18, plan.TagRules{}, jobs.New()) // jobs not served: nothing measured
	if _, err := lib.Scan(context.Background()); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, lib)
	if _, body := get(t, server, "/wartung?art=loudness", "de"); !strings.Contains(body, "Zurzeit nicht möglich") {
		t.Errorf("loudness:\n%s", body)
	}

	doubled(t, albums, 1)
	if _, body := get(t, server, "/wartung/doppelte", "de"); !strings.Contains(body, "Ändern ist gerade nicht möglich") {
		t.Errorf("doubles:\n%s", body)
	}
}
