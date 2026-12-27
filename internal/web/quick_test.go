package web_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
	"kontor/internal/web"
)

// quickSite has albums and artists whose names need care in a search.
func quickSite(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	entry := func(folder, artist, id, title string) model.Entry {
		return model.Entry{Album: model.Album{Folder: folder, Artist: artist, Title: title, Tracks: 1},
			Tracks: []model.TrackRow{{Name: "1.flac", Tags: model.Tags{"MUSICBRAINZ_ALBUMARTISTID": {id}}}}}
	}
	err := repos.NewAlbums(d).Put([]model.Entry{
		entry("Ann/Deep Fog", "Ann", "", "Deep Fog"),
		entry("Ann/Fog", "Ann", "", "Fog"),
		entry("Bo/Möwe", "Bo", "", "Möwe"),
		entry("Cy/100%", "Cy_Do", "", "100% Sure"),
		entry("Dee/<i>", "Dee & <b>", "", `<script>alert(1)</script>`),
		entry("Fogg/Sea", "Fogg", "", "Sea"),
	})
	if err != nil {
		t.Fatal(err)
	}
	folders := testkit.Folders(t)
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)))
}

// The row that leads to the rest of a group is no hit.
var quickName = regexp.MustCompile(`<a class="r"[^>]*><span>([^<]*)</span>`)

// found are the names of the hits for text, in their order.
func found(t *testing.T, server *httptest.Server, text, lang string) []string {
	t.Helper()
	code, page := get(t, server, "/suche?teil=1&q="+url.QueryEscape(text), lang)
	if code != http.StatusOK {
		t.Fatalf("%q: %d", text, code)
	}
	var out []string
	for _, hit := range quickName.FindAllStringSubmatch(page, -1) {
		out = append(out, hit[1])
	}
	return out
}

func TestQuickSearch(t *testing.T) {
	server := quickSite(t)

	for name, one := range map[string]struct {
		text, lang string
		want       []string
	}{
		"begins before holds":  {"fog", "de", []string{"Fog", "Sea", "Deep Fog", "Fogg"}},
		"any case":             {"MÖW", "de", []string{"Möwe"}},
		"accents count":        {"mowe", "de", nil},
		"percent is itself":    {"%", "de", []string{"100% Sure"}},
		"underscore is itself": {"_", "de", []string{"100% Sure", "Cy_Do"}},
		"blank":                {"  ", "de", nil},
		"a page in German":     {"verlauf", "de", []string{"Verlauf"}},
		"a page in English":    {"history", "en", []string{"History"}},
		"an action":            {"zurücknehmen", "de", []string{"Änderung zurücknehmen"}},
	} {
		if got := found(t, server, one.text, one.lang); !slices.Equal(got, one.want) {
			t.Errorf("%s: %q, want %q", name, got, one.want)
		}
	}
}

// Names from the files are text, and no hit leads to anything but a page.
func TestQuickSafe(t *testing.T) {
	server := quickSite(t)

	_, hits := get(t, server, "/suche?teil=1&q=alert", "de")
	if strings.Contains(hits, "<script>") || !strings.Contains(hits, "&lt;script&gt;") {
		t.Errorf("a name is not escaped: %s", hits)
	}
	_, page := get(t, server, "/suche?q=Dee", "de")
	if strings.Contains(page, "Dee & <b>") || !strings.Contains(page, "Dee &amp; &lt;b&gt;") {
		t.Error("an artist is not escaped on the page")
	}

	// Every hit of an action is a page that is there, and only a link.
	for _, text := range []string{"a", "e", "n"} {
		_, hits := get(t, server, "/suche?teil=1&q="+text, "de")
		if strings.Contains(hits, "<form") || strings.Contains(hits, "<button") {
			t.Errorf("%q: a hit does more than lead to a page", text)
		}
	}
	if _, empty := get(t, server, "/suche", "de"); strings.Contains(empty, `class="r"`) {
		t.Error("hits without a text")
	}
}

func TestQuickSignedOut(t *testing.T) {
	server := quickSite(t)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	for _, path := range []string{"/suche?q=fog", "/suche?teil=1&q=fog"} {
		res, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusSeeOther {
			t.Errorf("%s without sign-in: %d", path, res.StatusCode)
		}
	}
}

// crowded has more of a kind than a group shows, two libraries of audiobooks,
// and artists whose ID leads nowhere or is one of two.
func crowded(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	entry := func(artist, id, title string) model.Entry {
		return model.Entry{Album: model.Album{Folder: artist + "/" + title, Artist: artist, Title: title, Tracks: 1},
			Tracks: []model.TrackRow{{Name: "1.flac", Tags: model.Tags{"MUSICBRAINZ_ALBUMARTISTID": {id}}}}}
	}
	var entries []model.Entry
	for _, title := range []string{"Live at A", "Live at B", "Live at C", "Live at D", "Live at E", "Live at F", "Live"} {
		entries = append(entries, entry("Ann", "", title))
	}
	entries = append(entries, entry("Odd Id", "not-an-id", "One"),
		entry("Namesake", "11111111-1111-1111-1111-111111111111", "Two"), entry("Namesake", "22222222-2222-2222-2222-222222222222", "Three"))
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}

	bookFolders[d] = map[string]files.Folders{"Novels": testkit.Folders(t), "Plays": testkit.Folders(t)}
	for library, count := range map[string]int{"Novels": 7, "Plays": 1} {
		for i := range count {
			title := "Tide " + string(rune('A'+i))
			book := model.BookEntry{Folder: "Jo/" + title, Audio: 1, Format: "m4b", Book: model.Book{Title: title, Authors: []string{"Jo"}}}
			if err := repos.NewBooks(d, library).Put(book); err != nil {
				t.Fatal(err)
			}
		}
	}
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
}

// A group that shows not all says so in its heading, and a row leads to them.
func TestQuickCut(t *testing.T) {
	server := crowded(t)

	for text, wants := range map[string][]string{
		"live": {"Alben · 5 von 7</h2>", ">Alle in der Bibliothek zeigen<", `href="/bibliothek?q=live"`},
		"tide": {"Bücher · 5 von 8</h2>", ">Alle im Regal Novels zeigen<", `href="/hoerbuecher/Novels?q=tide"`, `href="/hoerbuecher/Plays?q=tide"`},
		"e":    {"Seiten · 5 von "},
	} {
		for _, path := range []string{"/suche?teil=1&q=", "/suche?q="} {
			_, page := get(t, server, path+text, "de")
			for _, want := range wants {
				if !strings.Contains(page, want) {
					t.Errorf("%s%s lacks %q", path, text, want)
				}
			}
		}
	}
	if _, hits := get(t, server, "/suche?teil=1&q=live", "de"); !strings.Contains(hits, `aria-label="Alben · 5 von 7"`) {
		t.Error("the group is not named as cut")
	}
}

// albumSite has these albums and two libraries of audiobooks, each with these
// books.
func albumSite(t *testing.T, albums []model.Entry, novels []model.Book) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	if err := repos.NewAlbums(d).Put(albums); err != nil {
		t.Fatal(err)
	}
	bookFolders[d] = map[string]files.Folders{"Novels": testkit.Folders(t), "Plays": testkit.Folders(t)}
	for library := range bookFolders[d] {
		for _, book := range novels {
			if err := repos.NewBooks(d, library).Put(model.BookEntry{Folder: book.Title, Audio: 1, Format: "m4b", Book: book}); err != nil {
				t.Fatal(err)
			}
		}
	}
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
}

// byArtists is one album of each artist.
func byArtists(artists ...string) (out []model.Entry) {
	for _, artist := range artists {
		out = append(out, model.Entry{Album: model.Album{Folder: artist, Artist: artist, Title: "One", Tracks: 1}})
	}
	return out
}

// Of more artists than are shown, the one named just so is there, first.
func TestQuickExactArtist(t *testing.T) {
	server := albumSite(t, byArtists("Alive A", "Alive B", "Alive C", "Alive D", "Alive E", "Live"), nil)

	_, hits := get(t, server, "/suche?teil=1&q=live", "de")
	_, artists, _ := strings.Cut(hits, `aria-label="Künstler`)
	names := quickName.FindAllStringSubmatch(artists, -1)
	if len(names) != 5 || names[0][1] != "Live" {
		t.Errorf("%q", names)
	}
	if !strings.Contains(artists, ">Ihre Alben in der Bibliothek zeigen<") {
		t.Error("no row to their albums")
	}
}

func TestQuickNoAuthor(t *testing.T) {
	server := albumSite(t, nil, []model.Book{{Title: "Tide"}})

	_, hits := get(t, server, "/suche?teil=1&q=tide", "de")
	if !strings.Contains(hits, "<small>Novels</small>") {
		t.Errorf("%s", hits)
	}
}

// Numbers are written as the language does.
func TestQuickThousands(t *testing.T) {
	var many []string
	for i := range 1001 {
		many = append(many, fmt.Sprintf("Fog %04d", i))
	}
	server := albumSite(t, byArtists(many...), nil)

	_, hits := get(t, server, "/suche?teil=1&q=fog", "de")
	for _, want := range []string{"Alben · 5 von 1.001</h2>", `data-said="10 von 2.002 Treffern"`} {
		if !strings.Contains(hits, want) {
			t.Errorf("lacks %q", want)
		}
	}
}

// An artist whose ID names no page, or one of several, leads to the wall.
func TestQuickArtistLink(t *testing.T) {
	server := crowded(t)

	for text, want := range map[string]string{"odd": `href="/bibliothek?q=Odd&#43;Id"`, "namesake": `href="/bibliothek?q=Namesake"`} {
		_, hits := get(t, server, "/suche?teil=1&q="+text, "de")
		if !strings.Contains(hits, want) || strings.Contains(hits, `href="/kuenstler/`) {
			t.Errorf("%s: %s", text, hits)
		}
	}
}

func TestQuickShelves(t *testing.T) {
	server := crowded(t)

	for text, want := range map[string][]string{
		"hörbücher ·": {"Hörbücher · Novels", "Hörbücher · Plays"},
		"wartung ·":   {"Wartung · Novels", "Wartung · Plays"},
	} {
		if got := found(t, server, text, "de"); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// The page of the search lies under no point of the menu, and its menu has the
// numbers of any other page.
func TestQuickMenu(t *testing.T) {
	server := crowded(t)
	nav := func(path string) string {
		_, page := get(t, server, path, "de")
		_, rest, _ := strings.Cut(page, `<nav class="nav`)
		menu, _, _ := strings.Cut(rest, "</nav>")
		return menu
	}

	search := nav("/suche")
	if strings.Contains(search, "aria-current") {
		t.Error("an entry is marked")
	}
	if other := strings.ReplaceAll(nav("/verlauf"), ` aria-current="page"`, ""); other != search {
		t.Errorf("the menu differs:\n%s\n%s", search, other)
	}
}

// Every page and action of the search is there, and no answer is kept.
func TestQuickLinks(t *testing.T) {
	server := crowded(t)

	for _, link := range web.QuickLinks() {
		if code, _ := get(t, server, link, "de"); code != http.StatusOK {
			t.Errorf("%s: %d", link, code)
		}
	}
	for _, path := range []string{"/suche?q=a", "/suche?teil=1&q=a"} {
		req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
		req.AddCookie(&http.Cookie{Name: "kontor_session", Value: tokens[server]})
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if got := res.Header.Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, got)
		}
	}
}
