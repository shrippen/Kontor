package web_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// Every artist has a page (#462): one without a MusicBrainz ID by the name, one
// with an ID there; an album that names none counts for the artist of the name,
// unless namesakes share it.
func TestArtistByName(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	entries := []model.Entry{credit("Ann/One", "Ann", annID, groupID(1)), credit("Ann/Demo", "ann", "", ""),
		credit("Odd/One", "Odd & Co", "", ""), credit("Both/One", "Both", annID+"/"+boID, ""),
		credit("Same/One", "Same", groupID(1), ""), credit("Same/Two", "Same", groupID(2), ""), credit("Same/Three", "Same", "", ""),
		credit("V/A", model.VariousArtists, model.VariousArtistsID, "")}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	holds(t, server, "/album/Odd/One", `href="/kuenstler?name=Odd&#43;%26&#43;Co"`)
	holds(t, server, "/album/V/A", `href="/kuenstler?name=Various&#43;Artists"`)
	holds(t, server, "/kuenstler?name=odd+%26+co", "Odd &amp; Co</h1>", `href="/album/Odd/One"`, "1 Album", "Bei MusicBrainz suchen", `name="suche" value="Odd &amp; Co"`, "!/fragen", "!/kuenstlerbild")
	holds(t, server, "/kuenstler?name=Both", `href="/album/Both/One"`, "Bei MusicBrainz suchen")
	holds(t, server, "/kuenstler?name=Various+Artists", `href="/album/V/A"`, "!Was fehlt", "!Bei MusicBrainz suchen")

	holds(t, server, "/kuenstler/"+annID, `href="/album/Ann/One"`, `href="/album/Ann/Demo"`, "2 Alben", "Diskografie laden")
	if status, to := leadsTo(t, server, "/kuenstler?name=ANN"); status != http.StatusFound || to != "/kuenstler/"+annID {
		t.Errorf("a name with one ID: %d %q", status, to)
	}

	holds(t, server, "/kuenstler?name=Same", `href="/album/Same/One"`, `href="/album/Same/Three"`, "mehrere Künstler", `href="/kuenstler/`+groupID(2)+`"`)
	holds(t, server, "/kuenstler/"+groupID(1), `href="/album/Same/One"`, "!/album/Same/Two", "!/album/Same/Three")
	if status, _ := get(t, server, "/kuenstler?name=Nobody", "de"); status != http.StatusNotFound {
		t.Errorf("nobody: %d", status)
	}
}

// Spellings of one artist are one, and what is there by its title alone is not
// missing; an album without an artist is nobody's.
func TestArtistSpellings(t *testing.T) {
	d := testkit.Database(t)
	albums := repos.NewAlbums(d)
	noGroup := func(folder, artist, id, title string) model.Entry {
		e := credit(folder, artist, id, "")
		e.Album.Title = title
		return e
	}
	entries := []model.Entry{credit("A/None", "", annID, groupID(1)), credit("B/One", "Guns N’ Roses", annID, groupID(2)), credit("B/Two", "Guns N' Roses", annID, groupID(3)),
		noGroup("C/Three", "Guns N' Roses", "", "Old Fog (Remastered)"), credit("F/None", "", "", ""),
		credit("N/1", "Nirvana", groupID(8), ""), credit("N/2", "Nirvana", groupID(9), ""), credit("N/3", "Nirvana UK", groupID(9), ""), credit("N/4", "Nirvana UK", "", ""),
		credit("V/A", "Verschiedene", model.VariousArtistsID, "")}
	if err := albums.Put(entries); err != nil {
		t.Fatal(err)
	}
	if err := repos.NewWatched(d).SetGroups(annID, []model.ReleaseGroup{{ID: groupID(4), Title: "Old Fog", Type: "Album", FirstDate: "1999"},
		{ID: groupID(5), Title: "Open Sea", Type: "Album", FirstDate: "2001"}}, model.ListWhole, time.Now()); err != nil {
		t.Fatal(err)
	}
	server := serve(t, d, library.New(albums, repos.NewMark(d), nil, rules(t)))

	holds(t, server, "/kuenstler/"+annID, "4 Alben", `href="/album/C/Three"`, "!/album/F/None", "1 von 2 vorhanden", "Open Sea", "!>Old Fog<")
	holds(t, server, "/kuenstler/"+groupID(9), "3 Alben", `href="/album/N/4"`, "!/album/N/1")
	holds(t, server, "/kuenstler?name=Verschiedene", `href="/album/V/A"`, "!Was fehlt")
	holds(t, server, "/kuenstler/"+model.VariousArtistsID, "Verschiedene</h1>", `href="/album/V/A"`, "!Was fehlt", "!Beobachten")
}

// The page of an artist lists its concerts.
func TestArtistConcerts(t *testing.T) {
	w, store, _ := concertWorld(t)
	holds(t, w, "/kuenstler/"+annID, `!id="konzerte"`)
	keepGigs(t, store, time.Now(), gigAt("near", 3, 10.1))
	holds(t, w, "/kuenstler/"+annID, `id="konzerte"`, "Hall near", "11 km")
	holds(t, w, "/kuenstler/"+boID, "!Hall near")
}

// leadsTo is where a page sends the browser on to.
func leadsTo(t *testing.T, server *httptest.Server, path string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
	req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	return res.StatusCode, res.Header.Get("Location")
}
