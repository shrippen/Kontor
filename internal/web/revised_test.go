package web_test

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// The changed entries show side by side and can be hidden (Z-03).
func TestRevisedPage(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	const more = 5
	for i := range 200 + more {
		folder := fmt.Sprintf("Ann/Fog %03d", i)
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: folder, Artist: "Ann", Title: fmt.Sprintf("Fog %03d", i), ReleaseID: groupID(1)}}}); err != nil {
			t.Fatal(err)
		}
		changes := []model.Revision{{Tag: "ARTIST", Tracks: []string{"1-1", "1-2"}, Is: "<Joe>", Now: "久石譲"}, {Tag: model.TagReleaseID, Is: "x"}}
		if err := albums.SetRevised(folder, groupID(1), changes, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	shows, form := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))))

	shows("/wartung", `href="/wartung/eintraege"`)
	shows("/wartung/eintraege", "Fog 000", "&lt;Joe&gt; → <ins>久石譲</ins>", "1-1, 1-2", "gibt es dort nicht mehr", "release/"+groupID(1), `formaction="/abgleich-holen/Ann/Fog%20000"`)
	if body := shows("/wartung/eintraege"); strings.Count(body, "<tr>") != 200+1 || strings.Contains(body, "verglichen") {
		t.Errorf("%d rows for 200 albums and a head", strings.Count(body, "<tr>"))
	}
	form("/wartung/eintraege/ausblenden", url.Values{"folder": {"Ann/Fog 000"}}, http.StatusSeeOther)
	if all, err := albums.Revised(); err != nil || len(all) != 200+more-1 || strings.HasSuffix(all[0].Folder, "000") {
		t.Errorf("%d, %v", len(all), err)
	}
}

// A single change takes a single line; of many the first show, the others
// fold. Albums not asked for yet are told.
func TestRevisedLines(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	many := []model.Revision{{Tag: "ALBUM", Is: "a", Now: "b"}, {Tag: "DATE", Is: "1", Now: "2"}, {Tag: "LABEL", Is: "c", Now: "d"}, {Tag: "BARCODE", Is: "", Now: "4"}, {Tag: "RELEASECOUNTRY", Is: "XE", Now: "DE"}}
	changes := map[string][]model.Revision{"Ann/Fog": {{Tag: "LABEL", Is: "Paper Kite", Now: "Kaimauer Records"}}, "Bo/Sea": many, "Cy/Sun": nil}
	for folder, changed := range changes {
		artist, title, _ := strings.Cut(folder, "/")
		if err := albums.Put([]model.Entry{{Album: model.Album{Folder: folder, Artist: artist, Title: title, ReleaseID: groupID(1)}}}); err != nil {
			t.Fatal(err)
		}
		if changed == nil {
			continue
		}
		if err := albums.SetRevised(folder, groupID(1), changed, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	shows, _ := visit(t, serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t))))

	body := shows("/wartung/eintraege", "2 von 3 Alben")
	inOrder(t, body, "Fog", "Label: Paper Kite → <ins>Kaimauer Records</ins>", "musicbrainz.org/release/", "Ausblenden",
		"Sea", "Label: c → <ins>d</ins>", "Weitere: 2", "Barcode: <ins>4</ins>", "Land: XE → <ins>DE</ins>")
	if strings.Count(body, "Weitere:") != 1 {
		t.Error("few changes fold too")
	}
}

// Every title a change is about can be read, and when the album was compared.
func TestRevisedTracks(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	if err := albums.Put([]model.Entry{{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", ReleaseID: groupID(1)}}}); err != nil {
		t.Fatal(err)
	}
	var tracks []string
	for i := range 12 {
		tracks = append(tracks, fmt.Sprintf("1-%d", i+1))
	}
	asked := time.Date(2026, 12, 2, 8, 30, 0, 0, time.Local)
	if err := albums.SetRevised("Ann/Fog", groupID(1), []model.Revision{{Tag: "ARTIST", Tracks: tracks, Is: "Joe", Now: "Jo"}}, asked, asked); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	body := holds(t, server, "/wartung/eintraege", "gefragt am 02.12.2026 08:30", `data-label="Neu"`)
	inOrder(t, body, "1-1, 1-2, 1-3, 1-4, 1-5 +7", `<details class="fold">`, "Alle Titel: 12", "1-6, 1-7, 1-8, 1-9, 1-10, 1-11, 1-12")
	if _, body := get(t, server, "/wartung/eintraege", "en"); !strings.Contains(body, `data-label="New"`) {
		t.Error("the label of the card is long:", body)
	}
}

// With all differences hidden the page says so, not that there are none, and
// brings them back.
func TestRevisedAllHidden(t *testing.T) {
	d := testkit.Database(t)
	albums, folders := repos.NewAlbums(d), testkit.Folders(t)
	testkit.Audio(t, filepath.Join(folders[model.RootLibrary], "Ann/Fog/1.flac"),
		model.Tags{"ALBUM": {"Fog"}, "ALBUMARTIST": {"Ann"}, "TITLE": {"One"}, model.TagReleaseID: {groupID(1)}})
	lib := library.New(albums, repos.NewMark(d), folders, rules(t))
	server, _ := serveInbox(t, d, lib, folders, nil)
	if _, err := lib.Scan(context.Background()); err != nil { // all of the music is known
		t.Fatal(err)
	}
	if err := albums.SetRevised("Ann/Fog", groupID(1), []model.Revision{{Tag: "LABEL", Is: "a", Now: "b"}}, time.Now(), time.Now()); err != nil {
		t.Fatal(err)
	}
	shows, form := visit(t, server)

	form("/wartung/eintraege/ausblenden", url.Values{"folder": {"Ann/Fog"}}, http.StatusSeeOther)
	body := shows("/wartung/eintraege", "Alle Abweichungen sind ausgeblendet.", `action="/wartung/eintraege/einblenden"`)
	if strings.Contains(body, "nirgends so") {
		t.Error("says there never was one:", body)
	}
	// While not all of the music is known, nothing is said of all of it.
	if err := albums.SetShut(model.Shut{"Bo"}); err != nil {
		t.Fatal(err)
	}
	body = shows("/wartung/eintraege", "/wartung#grund", "Alben mit ausgeblendeten Abweichungen: 1", `action="/wartung/eintraege/einblenden"`)
	if strings.Contains(body, "Alle Abweichungen") {
		t.Error("speaks of all:", body)
	}
	form("/wartung/eintraege/einblenden", url.Values{}, http.StatusSeeOther)
	shows("/wartung/eintraege", "Label: a → <ins>b</ins>")
}
