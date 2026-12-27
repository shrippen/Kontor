package web_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/discover"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// finding are the services of databases a test made itself.
var finding = map[*sql.DB]*discover.Service{}

// nobody answers like a source and a catalogue that know nothing.
type nobody struct{ err error }

func (n nobody) Similar(context.Context, model.Artist) ([]model.Artist, error) {
	if n.err != nil {
		return nil, n.err
	}
	return []model.Artist{{ID: boID, Name: "Bo"}}, nil
}

func (nobody) Discography(context.Context, string) ([]model.ReleaseGroup, error) { return nil, nil }

func finder(t *testing.T, d *sql.DB, sources ...discover.Named) *discover.Service {
	t.Helper()
	return discover.New(discover.Parts{Store: repos.NewDiscover(d), Watched: repos.NewWatched(d), Albums: repos.NewAlbums(d),
		Sources: sources, Catalogue: nobody{}, Queue: runQueue(t)})
}

func findsOf(t *testing.T, d *sql.DB) *discover.Service {
	t.Helper()
	if made := finding[d]; made != nil {
		return made
	}
	return finder(t, d, discover.Named{Name: model.ServiceDeezer, Source: nobody{}})
}

// discoverWorld serves a library of Ann with these sources; nil is off.
func discoverWorld(t *testing.T, artistID string, sources ...discover.Named) (*httptest.Server, *sql.DB) {
	t.Helper()
	d := testkit.Database(t)
	if err := repos.NewAlbums(d).Put([]model.Entry{credit("Ann/One", "Ann", artistID, groupID(1))}); err != nil {
		t.Fatal(err)
	}
	finding[d] = finder(t, d, sources...)
	t.Cleanup(func() { delete(finding, d) })
	server := serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
	return server, d
}

var deezerOnly = discover.Named{Name: model.ServiceDeezer, Source: nobody{}}

// Before the first search, and where no album names its artist, the page
// says what is missing; switched off it says how to switch on.
func TestDiscoverEmpty(t *testing.T) {
	w, _ := discoverWorld(t, annID, deezerOnly)
	holds(t, w, "/entdecken", "Noch nicht gesucht", "Jetzt suchen", `href="/entdecken" aria-current="page"`)

	w, _ = discoverWorld(t, "", deezerOnly)
	holds(t, w, "/entdecken", "MusicBrainz-ID")

	w, _ = discoverWorld(t, annID)
	holds(t, w, "/entdecken", "discover: true", "!Jetzt suchen")
}

func TestDiscoverPage(t *testing.T) {
	w, d := discoverWorld(t, annID, deezerOnly)
	store := repos.NewDiscover(d)
	if err := store.SetFound([]model.Similar{{Artist: model.Artist{ID: boID, Name: "Bo <b>"}, Because: []string{"Ann", "Cy", "Di"}},
		{Artist: model.Artist{Name: "Nameless & Co"}, Because: []string{"Ann"}}}); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewWatched(d).SetGroups(annID, []model.ReleaseGroup{{ID: groupID(2), Title: "Old <Fog>", Type: "Album", FirstDate: "1999"}},
		model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}

	holds(t, w, "/entdecken", "Bo &lt;b&gt;", `href="/kuenstler/`+boID+`"`, "ähnlich wie Ann, Cy und Di", "Beobachten",
		"Nameless &amp; Co", `action="/kuenstler/suchen"`, "Old &lt;Fog&gt;", `href="/kuenstler/`+annID+`?ansicht=fehlt"`,
		"!<b>Bo", `!action="/kuenstler/`+annID+`/holen"`)
	if _, body := get(t, w, "/entdecken", "en"); !strings.Contains(body, "similar to Ann, Cy and Di") {
		t.Error("no English")
	}

	for _, form := range []url.Values{{"art": {"artist"}, "id": {boID}, "name": {"Bo <b>"}}, {"art": {"album"}, "id": {groupID(2)}, "name": {"Ann – Old <Fog>"}}} {
		if status, at := postLocation(t, w, "/entdecken/ausblenden", form); status != http.StatusSeeOther || at != "/entdecken" {
			t.Fatal(status, at)
		}
	}
	holds(t, w, "/entdecken", "Ausgeblendet (2)", "Wieder zeigen", "Nameless", `!href="/kuenstler/`+boID+`"`, `!id="`+groupID(2)+`"`)

	if status, _ := postLocation(t, w, "/entdecken/einblenden", url.Values{"art": {"artist"}, "id": {boID}, "name": {"Bo <b>"}}); status != http.StatusSeeOther {
		t.Fatal(status)
	}
	holds(t, w, "/entdecken", "Ausgeblendet (1)", `href="/kuenstler/`+boID+`"`)

	if status, _ := postLocation(t, w, "/entdecken/ausblenden", url.Values{"art": {"x"}}); status != http.StatusBadRequest {
		t.Error(status)
	}
}

// "Jetzt suchen" runs, and a refused key is said without stopping the rest.
func TestDiscoverNow(t *testing.T) {
	w, d := discoverWorld(t, annID, discover.Named{Name: model.ServiceLastfm, Source: nobody{err: model.ErrKeyRefused}}, deezerOnly)
	if status, at := postLocation(t, w, "/entdecken/suchen", nil); status != http.StatusSeeOther || at != "/entdecken" {
		t.Fatal(status, at)
	}
	for range 200 {
		if found, err := repos.NewDiscover(d).Found(); err != nil || len(found) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	holds(t, w, "/entdecken", "Bo", "ähnlich wie Ann", "Last.fm lehnt den Schlüssel ab")
}

// speedDiscover gives each of 900 artists an ID, 20 albums at MusicBrainz and
// some plays, and keeps the most suggestions there are.
func speedDiscover(t *testing.T, d *sql.DB) {
	t.Helper()
	const artist = `'aaaaaaaa-0000-0000-0000-' || printf('%012d', substr(artist, 8))`
	for _, query := range []string{
		`UPDATE albums SET artist_id = ` + artist,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20)
			INSERT INTO discography (artist_id, group_id, title, type, secondary, date)
			SELECT artist_id, artist_id || '-' || i, 'Lost ' || i, 'Album', '[]', '2001' FROM (SELECT DISTINCT artist_id FROM albums), n`,
		`INSERT INTO discover_plays (name, plays) SELECT DISTINCT lower(artist), 3 FROM albums`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 300)
			INSERT INTO discover_found (pos, artist_id, name, because) SELECT i, '', 'Found ' || i, '["Artist 1"]' FROM n`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

// Folders nobody may look into are told here as elsewhere.
func TestDiscoverShut(t *testing.T) {
	w, d := discoverWorld(t, annID, deezerOnly)
	if err := repos.NewAlbums(d).SetShut(model.Shut{"Ann/Two"}); err != nil {
		t.Fatal(err)
	}
	holds(t, w, "/entdecken", `class="scan-strip"`)
}
