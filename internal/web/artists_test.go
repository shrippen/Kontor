package web_test

import (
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
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
)

const (
	annID = "aaaaaaaa-0000-0000-0000-000000000001"
	boID  = "aaaaaaaa-0000-0000-0000-000000000002"
)

func groupID(n int) string { return fmt.Sprintf("bbbbbbbb-0000-0000-0000-%012d", n) }

// credit is an album of the catalogue that names its artist and group.
func credit(folder, artist, artistID, group string) model.Entry {
	return model.Entry{
		Album: model.Album{Folder: folder, Artist: artist, Title: folder, Tracks: 1},
		Tracks: []model.TrackRow{{Name: "01.flac", Tags: model.Tags{
			model.TagAlbumArtistID: {artistID}, model.TagReleaseGroupID: {group}}}},
	}
}

// visit gives shows, which reads a page and wants these parts on it, and
// form, which sends one and wants this status.
func visit(t *testing.T, server *httptest.Server) (shows func(string, ...string) string, form func(string, url.Values, int)) {
	shows = func(path string, want ...string) string {
		t.Helper()
		code, body := get(t, server, path, "de")
		if code != http.StatusOK {
			t.Errorf("%s: %d", path, code)
		}
		for _, part := range want {
			if !strings.Contains(body, part) {
				t.Errorf("%s: no %q", path, part)
			}
		}
		return body
	}
	form = func(path string, values url.Values, want int) {
		t.Helper()
		if got := post(t, server, path, values, "same-origin"); got != want {
			t.Errorf("POST %s %v: %d, want %d", path, values, got, want)
		}
	}
	return shows, form
}

// From the suggestions to a watched artist with a new release, its
// discography, hiding and stopping; the forms refuse what is not one.
func TestArtistPages(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	albums, watched := repos.NewAlbums(d), repos.NewWatched(d)
	entries := []model.Entry{credit("Ann/One", "Ann", annID, groupID(1)), credit("Ann/Two", "Ann", annID, groupID(2)),
		credit("Ann/Three", "Ann", annID, groupID(3)), credit("V/A", "Various Artists", model.VariousArtistsID, groupID(9)),
		credit("Both/One", "Both", annID+"/"+boID, groupID(8))}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	shows, form := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))))

	if body := shows("/neues/beobachtet", "Vorschläge", "Alben: 3", `value="`+annID+`"`, "Noch wird niemand"); strings.Contains(body, "Various Artists") {
		t.Error("Various Artists is suggested")
	}
	shows("/album/Ann/One", `href="/kuenstler/`+annID+`"`)
	if body := shows("/album/Both/One"); strings.Contains(body, `href="/kuenstler/`+annID) {
		t.Error("two IDs in one value make a link that leads nowhere")
	}

	form("/kuenstler/beobachten", url.Values{"id": {annID}, "name." + annID: {"Ann"}}, http.StatusSeeOther)
	today := time.Now().Format(model.DateFormat)
	if err := watched.SetGroups(annID, []model.ReleaseGroup{
		{ID: groupID(1), Title: "Old Fog", Type: "Album", FirstDate: "1999"},
		{ID: groupID(4), Title: "Open Sea", Type: "Album", FirstDate: today},
		{ID: groupID(5), Title: "Far Shore", Type: "Album", FirstDate: "2999"},
	}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	shows("/neues", "Open Sea", "release-group/"+groupID(4))
	shows("/neues/angekuendigt", "Far Shore")
	shows("/neues/beobachtet", "Nicht mehr beobachten", "Jetzt fragen")
	shows("/kuenstler/"+annID, "vorhanden 1 von 3", "Old Fog", `href="/album/Ann/One"`, "fehlt")
	shows("/kuenstler/"+boID, "Diskografie laden", "Beobachten")

	form("/kuenstler/ausblenden", url.Values{"id": {groupID(4)}}, http.StatusSeeOther)
	shows("/neues/angekuendigt", "Far Shore")
	if body := shows("/neues"); strings.Contains(body, "Open Sea") {
		t.Error("a hidden release shows")
	}
	form("/kuenstler/"+annID+"/profil", url.Values{"art": {"EP", "nonsense"}, "ab": {"2020-01-01"}, "modus": {"fetch"}, "qualitaet": {"hires"}}, http.StatusSeeOther)
	all, err := watched.All()
	if err != nil || len(all) != 1 || strings.Join(all[0].Kinds, " ") != "EP" || all[0].Since != "2020-01-01" || all[0].Mode != model.WatchFetch || all[0].Quality != model.QualityHiRes {
		t.Errorf("profile: %+v, %v", all, err)
	}

	form("/kuenstler/"+annID+"/profil", url.Values{"ab": {"soon"}}, http.StatusBadRequest)
	form("/kuenstler/"+annID+"/profil", url.Values{"ab": {"2020-01-01"}, "modus": {"always"}, "qualitaet": {"hires"}}, http.StatusBadRequest)
	form("/kuenstler/beobachten", url.Values{"id": {"x"}}, http.StatusBadRequest)
	form("/kuenstler/suchen", url.Values{"suche": {" "}}, http.StatusBadRequest)
	form("/kuenstler/"+boID+"/fragen", nil, http.StatusSeeOther)
	shows("/kuenstler/"+boID, "Kontor arbeitet")
	form("/kuenstler/suchen", url.Values{"suche": {"Bo & Co"}}, http.StatusSeeOther)
	shows("/neues/beobachtet?suche=Bo+%26+Co", "Kontor arbeitet")
	form("/kuenstler/"+annID+"/nicht-mehr", nil, http.StatusSeeOther)
	shows("/neues/beobachtet", "Noch wird niemand")
}

// A label shows as one, its releases with their artist (B-05).
func TestLabelPages(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	watched := repos.NewWatched(d)
	shows, form := visit(t, serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))))

	form("/kuenstler/beobachten", url.Values{"was": {"band"}, "id": {annID}}, http.StatusBadRequest)
	form("/kuenstler/beobachten", url.Values{"was": {"label"}, "id": {annID}, "name." + annID: {"Harbour Records"}}, http.StatusSeeOther)
	today := time.Now().Format(model.DateFormat)
	if err := watched.SetGroups(annID, []model.ReleaseGroup{{ID: groupID(4), Title: "Open Sea", Type: "Album", Secondary: []string{"Soundtrack"}, FirstDate: today, Artist: "Bo & Cy"}}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	shows("/neues/beobachtet", "Harbour Records", ">Label</span>")
	shows("/neues", "Open Sea", "Bo &amp; Cy", `<small>Harbour Records</small>`)
	shows("/kuenstler/"+annID, "https://musicbrainz.org/label/"+annID, "Veröffentlichungen ab "+today[:4]+"<", "Bo &amp; Cy")

	form("/kuenstler/suchen", url.Values{"was": {"series"}, "suche": {"Bo"}}, http.StatusSeeOther)
	shows("/neues/beobachtet?suche=Bo&was=series", "Kontor arbeitet", `<option value="series" selected>`)
	form("/kuenstler/suchen", url.Values{"was": {"band"}, "suche": {"Bo"}}, http.StatusBadRequest)
}

// A new release goes to the downloads from both pages (B-02).
func TestArtistFetch(t *testing.T) {
	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	watched := repos.NewWatched(d)
	if err := watched.Add(model.Watched{Kind: model.WatchArtist, ID: annID, Name: "Ann", Since: "2020-01-01", Kinds: []string{"Album"}, Mode: model.WatchTell, Quality: model.QualityLossless}); err != nil {
		t.Fatal(err)
	}
	if err := watched.SetGroups(annID, []model.ReleaseGroup{{ID: groupID(4), Title: "Open Sea", Type: "Album", FirstDate: "2021"}}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	shows, form := visit(t, serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), nil, rules(t))))

	// Without a plugin there is nothing to press; asked for anyway, it waits.
	if body := shows("/neues"); strings.Contains(body, annID+"/holen") {
		t.Error("a release can be fetched without a plugin")
	}
	form("/kuenstler/"+annID+"/holen", url.Values{"werk": {groupID(7)}}, http.StatusNotFound)
	form("/kuenstler/"+annID+"/holen", url.Values{"werk": {groupID(4)}}, http.StatusSeeOther)
	shows("/neues", ">wartet</a>")
	shows("/kuenstler/"+annID, ">wartet</a>")
	shows("/neues/holen", "Open Sea")
}

// The page of the artists stays quick with a full library and 500 artists of
// 100 releases each, 50,000 in all, a label dating some of them otherwise.
func TestSpeedArtists(t *testing.T) {
	skipRaced(t)

	d, err := db.Open(filepath.Join(t.TempDir(), "kontor.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	id := func(i int) string { return fmt.Sprintf("aaaaaaaa-0000-0000-0000-%012d", i) }

	albums, watched := repos.NewAlbums(d), repos.NewWatched(d)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		entry := credit(fmt.Sprintf("Artist %d/Album %d", i%900, i), fmt.Sprintf("Artist %d", i%900), id(i%900), groupID(i))
		for range 11 {
			entry.Tracks = append(entry.Tracks, model.TrackRow{Name: fmt.Sprintf("%02d.flac", len(entry.Tracks)+1), Tags: entry.Tracks[0].Tags})
		}
		entries = append(entries, entry)
	}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	var shared []model.ReleaseGroup
	for i := range 500 {
		var groups []model.ReleaseGroup
		for n := range 100 {
			groups = append(groups, model.ReleaseGroup{ID: groupID(i*100 + n), Title: fmt.Sprintf("Release %d", n), Type: "Album", FirstDate: fmt.Sprintf("%d-05-01", 1980+n%40)})
		}
		if i == 7 {
			shared = slices.Clone(groups)
		}
		artist := model.Watched{Kind: model.WatchArtist, ID: id(i), Name: fmt.Sprintf("Artist %d", i), Since: "2019-01-01", Kinds: []string{"Album", "EP"}}
		if err := watched.Add(artist); err != nil {
			t.Fatal(err)
		}
		if err := watched.SetGroups(artist.ID, groups, model.ListWhole, time.Now()); err != nil {
			t.Fatal(err)
		}
	}

	for i := range shared {
		shared[i].FirstDate = "1979"
	}
	label := model.Watched{Kind: model.WatchLabel, ID: boID, Name: "Harbour", Since: "2019-01-01", Kinds: []string{"Album"}}
	if err := watched.Add(label); err != nil {
		t.Fatal(err)
	}
	if err := watched.SetGroups(label.ID, shared, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}

	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))
	for _, path := range []string{"/", "/neues", "/neues/angekuendigt", "/neues/beobachtet", "/neues/beobachtet?seite=3", "/kuenstler/" + id(7)} {
		timed(t, server, path)
	}
}
