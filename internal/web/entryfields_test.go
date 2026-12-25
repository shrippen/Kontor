package web_test

import (
	"database/sql"
	"html"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"kontor/internal/files/scan"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

const fogEntry = "/eingang/eintragen?folder=prepare%2FFog"

// fullDraft has every field an entry can have.
func fullDraft() model.Draft {
	return model.Draft{Title: "Fog & Sea", Artist: "Ann", Comment: "live in Bonn", Kind: "Album", Secondary: []string{"Live", "Remix"}, Date: "2021-05-04", Country: "DE",
		Barcode: "4006381333931", Label: "Harbour", CatalogNumber: "HB 7", Pictures: []string{"cover.jpg"},
		Discs: []model.DraftDisc{
			{Format: "CD", Title: "Day", Tracks: []model.DraftTrack{{Number: "1", Title: "Mist", Artist: "Ann", Length: 61 * time.Second}, {Number: "2", Title: "Rain <x>", Artist: "Bo", Length: 125 * time.Second}}},
			{Format: "CD", Title: "Night", Tracks: []model.DraftTrack{{Number: "1", Title: "Tide", Artist: "Cy", Length: 3 * time.Second}}},
		}}
}

// drafted serves the entry page of a draft with these sources.
func drafted(t *testing.T, draft model.Draft, sources ...model.DraftSource) *httptest.Server {
	t.Helper()
	server, _ := draftedIn(t, draft, sources...)
	return server
}

// draftedIn is drafted with the database behind it.
func draftedIn(t *testing.T, draft model.Draft, sources ...model.DraftSource) (*httptest.Server, *sql.DB) {
	t.Helper()
	d := testkit.Database(t)
	folders := testkit.Folders(t)
	testkit.Album(t, folders, "prepare/Fog", ".flac", 3)
	found, err := scan.Folder(folders, model.Place{Root: model.RootInbox, Rel: "prepare/Fog"})
	if err != nil {
		t.Fatal(err)
	}
	listed := model.Found{Folder: "prepare/Fog", Searched: time.Now(), Tries: 1, Files: len(found.Tracks)}
	if err := repos.NewMatches(d).Set(listed); err != nil {
		t.Fatal(err)
	}
	drafts := repos.NewDrafts(d)
	if err := drafts.Set("Fog", draft, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := drafts.SetFiles("Fog", listed.Files, listed.Bytes); err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if err := drafts.SetSources("Fog", source.Place, []model.DraftSource{source}); err != nil {
			t.Fatal(err)
		}
	}
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t))), d
}

var (
	inputs    = regexp.MustCompile(`<input[^>]*>|<select[^>]*>|<option[^>]*>`)
	attribute = regexp.MustCompile(`([a-z]+)="([^"]*)"`)
)

// sends lists what the browser would send with the form of this address, as
// "name=value" in the order of the page.
func sends(t *testing.T, body, action string) []string {
	t.Helper()
	_, form, ok := strings.Cut(body, `action="`+action+`"`)
	if !ok {
		t.Fatalf("no form to %s in\n%s", action, body)
	}
	form, _, _ = strings.Cut(form, "</form>")

	var out []string
	pick := ""
	for _, tag := range inputs.FindAllString(form, -1) {
		has := map[string]string{}
		for _, a := range attribute.FindAllStringSubmatch(tag, -1) {
			has[a[1]] = html.UnescapeString(a[2])
		}
		switch {
		case strings.HasPrefix(tag, "<select"):
			pick = has["name"]
		case strings.HasPrefix(tag, "<option"):
			if strings.Contains(tag, " selected") {
				out = append(out, pick+"="+has["value"])
			}
		case has["type"] != "checkbox" && has["type"] != "radio" || strings.Contains(tag, " checked"):
			out = append(out, has["name"]+"="+has["value"])
		}
	}
	return out
}

// What goes to MusicBrainz and what is saved, field by field. The page may
// look otherwise, these lists stay.
func TestEntryFields(t *testing.T) {
	other := fullDraft()
	other.Title, other.Date = "Fog and Sea", "2021"
	server := drafted(t, fullDraft(), model.DraftSource{Place: "Discogs", Address: "https://www.discogs.com/release/1", Draft: other})
	_, body := get(t, server, fogEntry, "de")

	const note = "Source: https://www.discogs.com/release/1\nTrack lengths from the audio files. Filled in with Kontor."
	back := server.URL + "/eingang/eintragen?" + url.Values{"folder": {filepath.Join("prepare", "Fog")}}.Encode()
	for action, want := range map[string][]string{
		"https://musicbrainz.org/release/add": {
			"name=Fog & Sea", "comment=live in Bonn", "status=official", "type=Album", "type=Live", "type=Remix", "barcode=4006381333931",
			"artist_credit.names.0.name=Ann", "artist_credit.names.0.artist.name=Ann",
			"events.0.date.year=2021", "events.0.date.month=05", "events.0.date.day=04", "events.0.country=DE",
			"labels.0.name=Harbour", "labels.0.catalog_number=HB 7", "urls.0.url=https://www.discogs.com/release/1",
			"mediums.0.format=CD", "mediums.0.name=Day",
			"mediums.0.track.0.number=1", "mediums.0.track.0.name=Mist", "mediums.0.track.0.artist_credit.names.0.name=Ann", "mediums.0.track.0.artist_credit.names.0.artist.name=Ann", "mediums.0.track.0.length=61000",
			"mediums.0.track.1.number=2", "mediums.0.track.1.name=Rain <x>", "mediums.0.track.1.artist_credit.names.0.name=Bo", "mediums.0.track.1.artist_credit.names.0.artist.name=Bo", "mediums.0.track.1.length=125000",
			"mediums.1.format=CD", "mediums.1.name=Night",
			"mediums.1.track.0.number=1", "mediums.1.track.0.name=Tide", "mediums.1.track.0.artist_credit.names.0.name=Cy", "mediums.1.track.0.artist_credit.names.0.artist.name=Cy", "mediums.1.track.0.length=3000",
			"edit_note=" + note, "redirect_uri=" + back,
		},
		"/eingang/eintragen/speichern": {
			"folder=prepare/Fog", "titel=Fog & Sea", "kuenstler=Ann", "art=Album", "zusatz=live in Bonn", "datum=2021-05-04", "land=DE", "barcode=4006381333931", "label=Harbour", "katalog=HB 7",
			"zusatzart=Live", "zusatzart=Remix",
			"0.format=CD", "0.titel=Day", "0.0.nummer=1", "0.0.titel=Mist", "0.0.kuenstler=Ann", "0.1.nummer=2", "0.1.titel=Rain <x>", "0.1.kuenstler=Bo",
			"1.format=CD", "1.titel=Night", "1.0.nummer=1", "1.0.titel=Tide", "1.0.kuenstler=Cy",
		},
		"/eingang/eintragen/uebernehmen": {"folder=prepare/Fog", "aus.title=", "aus.date="},
	} {
		got := sends(t, body, action)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s sends\n%q\nwant\n%q", action, got, want)
		}
	}
}
