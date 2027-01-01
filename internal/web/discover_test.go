package web_test

import (
	"context"
	"database/sql"
	"fmt"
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
	holds(t, w, "/entdecken", "Die Vorschläge sind aus", "!Jetzt suchen")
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
		"Nameless &amp; Co", `action="/kuenstler/suchen"`, "Old &lt;Fog&gt;", `href="/kuenstler/`+annID+`?ansicht=fehlt#fehlt"`,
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

// speedDiscover gives each artist an ID, 20 albums at MusicBrainz and some
// plays, and keeps the most suggestions there are.
func speedDiscover(t *testing.T, d *sql.DB) {
	t.Helper()
	const artist = `'aaaaaaaa-0000-0000-0000-' || printf('%012d', substr(artist, 8))`
	for _, query := range []string{
		`UPDATE albums SET artist_id = ` + artist,
		`INSERT INTO discover_plays (name, plays) SELECT DISTINCT lower(artist), 3 FROM albums`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 300)
			INSERT INTO discover_found (pos, artist_id, name, because) SELECT i, '', 'Found ' || i, '["Artist 1"]' FROM n`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

// speedTracks gives each album without tracks 18 with tags and lyrics, 126,000 as the
// owner has, and its album artists as a scan would.
func speedTracks(t *testing.T, d *sql.DB) {
	t.Helper()
	for _, query := range []string{
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 18)
			INSERT INTO tracks (folder, name, disc, track, title, artist, length_ms, codec, bitrate, sample_rate, bit_depth, pictures, lyrics, problem)
			SELECT folder, printf('%02d.flac', i), 1, i, 'Title ' || i, artist, 200000, 'flac', 900, 44100, 16, 1, 1, '' FROM albums, n
			WHERE folder NOT IN (SELECT folder FROM tracks)`,
		`INSERT OR REPLACE INTO track_tags (track_id, tags)
			SELECT id, json_object('ALBUMARTIST', json_array(artist), 'ARTIST', json_array(artist), 'LYRICS', json_array(printf('%.3000c', 'x')),
				'MUSICBRAINZ_ALBUMARTISTID', json_array('aaaaaaaa-0000-0000-0000-' || printf('%012d', substr(artist, 8)))) FROM tracks`,
		`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 20)
			INSERT INTO discography (artist_id, group_id, title, type, secondary, date)
			SELECT artist_id, artist_id || '-' || i, 'Lost ' || i, 'Album', '[]', '2001' FROM (SELECT DISTINCT artist_id FROM albums), n`,
		`INSERT OR IGNORE INTO album_artists (folder, artist_id, name) SELECT folder, artist_id, '' FROM albums`,
		`INSERT OR IGNORE INTO album_artists (folder, artist_id, name) SELECT folder, '', artist FROM albums`,
	} {
		if _, err := d.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
}

// The page stays fast in a large collection with many artists: it must not
// read the tags of the tracks.
func TestSpeedDiscover(t *testing.T) {
	skipRaced(t)
	const artists = 1800

	d := testkit.Database(t)
	entries := make([]model.Entry, 0, speedAlbums)
	for i := range speedAlbums {
		name := fmt.Sprintf("Artist %d", i%artists)
		entries = append(entries, model.Entry{Album: model.Album{Folder: fmt.Sprintf("%s/Album %d", name, i), Artist: name,
			Title: fmt.Sprintf("Album %d", i), Tracks: 18}})
	}
	albums := repos.NewAlbums(d)
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	speedDiscover(t, d)
	speedTracks(t, d)

	finding[d] = finder(t, d, deezerOnly)
	t.Cleanup(func() { delete(finding, d) })
	server := serve(t, d, library.New(albums, repos.NewMark(d), testkit.Folders(t), rules(t)))
	timed(t, server, "/entdecken")
}

// Folders nobody may look into are told here as elsewhere.
func TestDiscoverShut(t *testing.T) {
	w, d := discoverWorld(t, annID, deezerOnly)
	if err := repos.NewAlbums(d).SetShut(model.Shut{"Ann/Two"}); err != nil {
		t.Fatal(err)
	}
	holds(t, w, "/entdecken", `class="scan-strip"`)
}

// The page of a suggested artist names them, also once only a stored answer
// does, and sends that name to be watched.
func TestDiscoverArtistName(t *testing.T) {
	w, d := discoverWorld(t, annID, deezerOnly)
	store := repos.NewDiscover(d)
	if err := store.SetFound([]model.Similar{{Artist: model.Artist{ID: boID, Name: "Bo Found"}, Because: []string{"Ann"}}}); err != nil {
		t.Fatal(err)
	}
	cy := groupID(70)
	if err := store.SetSimilar(model.ServiceListenBrainz, annID, []model.Artist{{ID: cy, Name: "Cy Answered"}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for id, name := range map[string]string{boID: "Bo Found", cy: "Cy Answered"} {
		holds(t, w, "/kuenstler/"+id, name+"</h1>", `name="name.`+id+`" value="`+name+`"`)
	}
}
