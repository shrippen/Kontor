package web_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/concerts"
	"kontor/internal/services/library"
	"kontor/internal/settings"
	"kontor/internal/testkit"
)

// concertsAt are the services of databases a test set up for concerts.
var concertsAt = map[*sql.DB]*concerts.Service{}

// concertsOf is the service of a database: switched off unless a test says else.
func concertsOf(t *testing.T, d *sql.DB) *concerts.Service {
	t.Helper()
	if made := concertsAt[d]; made != nil {
		return made
	}
	return concerts.New(concerts.Parts{Store: repos.NewConcerts(d), Watched: repos.NewWatched(d), Plays: repos.NewDiscover(d),
		Albums: repos.NewAlbums(d), Queue: runQueue(t)})
}

// concertWorld serves pages with concerts switched on around 10°/10°, where
// Ann is watched.
func concertWorld(t *testing.T) (*httptest.Server, *repos.Concerts, *sql.DB) {
	t.Helper()
	d := testkit.Database(t)
	if err := repos.NewWatched(d).Add(model.Watched{ID: annID, Name: "Ann <b>", Kind: model.WatchArtist}); err != nil {
		t.Fatal(err)
	}
	lat, lon := 10.0, 10.0
	concertsAt[d] = concerts.New(concerts.Parts{Store: repos.NewConcerts(d), Watched: repos.NewWatched(d), Plays: repos.NewDiscover(d),
		Albums: repos.NewAlbums(d), MusicBrainz: silentEvents{}, ReadPlays: func(context.Context, time.Time) error { return nil }, Where: &settings.Concerts{Latitude: &lat, Longitude: &lon}, Queue: runQueue(t)})
	t.Cleanup(func() { delete(concertsAt, d) })
	server := serve(t, d, libraryOf(t, d))
	return server, repos.NewConcerts(d), d
}

// keepGigs puts concerts of Ann into the database, as a run at that time does.
func keepGigs(t *testing.T, store *repos.Concerts, at time.Time, concerts ...model.Concert) {
	t.Helper()
	for i := range concerts {
		concerts[i].Artist = annID
	}
	if err := errors.Join(store.Replace(model.ServiceMusicBrainz, annID, concerts, at),
		store.SetSource(model.ServiceMusicBrainz, model.TroubleNone, at)); err != nil {
		t.Fatal(err)
	}
}

func gigAt(id string, days int, lat float64) model.Concert {
	c := model.Concert{Source: model.ServiceMusicBrainz, ID: id, Date: time.Now().AddDate(0, 0, days).Format(model.DateFormat), Time: "20:00",
		Venue: model.Venue{Name: "Hall " + id, City: "Musterstadt"}, URL: "https://musicbrainz.org/event/" + id}
	if lat != 0 {
		c.Venue.At = &model.Point{Lat: lat, Lon: 10}
	}
	return c
}

// Switched off the page says how to switch on; before a search it says so; with
// nothing near it says that.
func TestConcertsEmpty(t *testing.T) {
	d := testkit.Database(t)
	off := serve(t, d, libraryOf(t, d))
	holds(t, off, "/konzerte", "Trage in den Einstellungen", "!Jetzt suchen", `href="/konzerte" aria-current="page"`, `href="/entdecken"`)

	w, store, _ := concertWorld(t)
	holds(t, w, "/konzerte", "Noch nicht gesucht", "Jetzt suchen", "Nur MusicBrainz")
	keepGigs(t, store, time.Now(), gigAt("far", 3, 20))
	holds(t, w, "/konzerte", "Kein angekündigtes Konzert im Umkreis von 100 km", "!Hall far")
}

func TestConcertsPage(t *testing.T) {
	w, store, _ := concertWorld(t)
	gone := gigAt("off", 4, 10.5)
	gone.Status = model.ConcertCancelled
	keepGigs(t, store, time.Now(), gigAt("near", 3, 10.1), gone, gigAt("lost", 5, 0))
	holds(t, w, "/konzerte", "Ann &lt;b&gt;", "Hall near", "Musterstadt", "11 km", "56 km", "beobachtet", "abgesagt",
		`href="https://musicbrainz.org/event/near"`, "MusicBrainz", "Zuletzt gesucht", "Umkreis 100 km", "Ein Konzert ohne bekannten Ort",
		`href="/kuenstler/`+annID+`"`)
	if _, body := get(t, w, "/konzerte", "en"); !strings.Contains(body, "cancelled") || !strings.Contains(body, "watched") {
		t.Error("no English")
	}
}

// A long list comes in pages; a source that failed is named.
func TestConcertsPaged(t *testing.T) {
	w, store, _ := concertWorld(t)
	var many []model.Concert
	for i := range 120 {
		many = append(many, gigAt(fmt.Sprintf("n%03d", i), i+1, 10.1))
	}
	keepGigs(t, store, time.Now(), many...)
	if err := store.SetSource(model.ServiceMusicBrainz, model.TroubleAnswer, time.Now()); err != nil {
		t.Fatal(err)
	}
	holds(t, w, "/konzerte", "Hall n000", "!Hall n119", "seite=1", "MusicBrainz hat nicht geantwortet")
	holds(t, w, "/konzerte?seite=1", "Hall n119")
}

// "Jetzt suchen" runs.
func TestConcertsNow(t *testing.T) {
	w, _, d := concertWorld(t)
	if status, at := postLocation(t, w, "/konzerte/suchen", nil); status != http.StatusSeeOther || at != "/konzerte" {
		t.Fatal(status, at)
	}
	for range 500 {
		if sources, err := repos.NewConcerts(d).Sources(); err != nil || len(sources) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error("no run")
}

func TestAPIConcerts(t *testing.T) {
	w, store, _ := concertWorld(t)
	secret := tokenOf(t, w)
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	near := gigAt("near", 3, 10.1)
	keepGigs(t, store, at, near, gigAt("lost", 5, 0))

	got := read(t, w, "/api/v1/concerts", secret)
	if got["on"] != true || got["ran"] != true || got["unplaced"] != 1.0 || got["radius_km"] != 100.0 || got["ticketmaster"] != false ||
		got["total"] != 1.0 || got["asked"] != "2026-12-01T03:00:00Z" && !strings.HasPrefix(got["asked"].(string), "2026-12-01") {
		t.Errorf("%v", got)
	}
	want := []any{map[string]any{"artist_id": annID, "artist": "Ann <b>", "title": "", "date": near.Date, "time": "20:00",
		"venue": "Hall near", "city": "Musterstadt", "country": "", "distance_km": 11.0, "status": "", "watched": true, "heard": false,
		"links": []any{map[string]any{"source": "musicbrainz", "url": "https://musicbrainz.org/event/near"}}}}
	if !reflect.DeepEqual(got["items"], want) {
		t.Errorf("items: %v", got["items"])
	}
	for _, wrong := range []string{"", "kontor_wrong"} {
		if res, _ := call(t, w, http.MethodGet, "/api/v1/concerts", wrong, ""); res.StatusCode != http.StatusUnauthorized {
			t.Error(wrong, res.StatusCode)
		}
	}
	if res, _ := call(t, w, http.MethodPost, "/api/v1/concerts", secret, ""); res.StatusCode != http.StatusMethodNotAllowed {
		t.Error(res.StatusCode)
	}
}

// silentEvents is a MusicBrainz that knows no event.
type silentEvents struct{}

func (silentEvents) Events(context.Context, []string, time.Time) ([]model.Concert, error) {
	return nil, nil
}

func (silentEvents) Places(context.Context, []string) ([]model.Venue, error) { return nil, nil }

func libraryOf(t *testing.T, d *sql.DB) *library.Service {
	t.Helper()
	return library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t))
}

// Concerts are a tab under "Entdecken", not a point of the menu; the search
// from anywhere finds them.
func TestConcertsTab(t *testing.T) {
	w, _, _ := concertWorld(t)
	tabs := []string{`<nav class="tabs" aria-label="Entdecken">`, `href="/konzerte"`, ">Musik</a>"}
	holds(t, w, "/entdecken", append(tabs, `<a href="/entdecken" aria-current="page">Musik</a>`, `<a href="/konzerte">Konzerte</a>`)...)
	holds(t, w, "/konzerte", append(tabs, `<a href="/konzerte" aria-current="page">Konzerte</a>`, `<a href="/entdecken">Musik</a>`)...)
	holds(t, w, "/bibliothek", `!href="/konzerte"`)
	holds(t, w, "/suche?q=Konzert", `href="/konzerte"`)
	if _, body := get(t, w, "/konzerte", "en"); !strings.Contains(body, ">Music</a>") {
		t.Error("no English")
	}
}
