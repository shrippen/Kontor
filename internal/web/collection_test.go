package web_test

import (
	"fmt"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/files"
	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// track is one of an album, with what else its tags hold.
func track(n int, title, artist string, more model.Tags) model.TrackRow {
	tags := model.Tags{"ALBUM": {"Fog"}, "TITLE": {title}, "ARTIST": {artist}}
	for name, values := range more {
		tags[name] = values
	}
	return model.TrackRow{Name: fmt.Sprintf("%02d.flac", n), Number: n, Title: title, Artist: artist, Track: model.Track{Tags: tags}}
}

// collection serves an album with a cover, a sampler without one, and a
// library of audiobooks.
func collection(t *testing.T) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	folk := model.Tags{"GENRE": {"Folk"}}
	if err := repos.NewAlbums(d).Put([]model.Entry{
		{Album: model.Album{Folder: "Ann/Fog", Artist: "Ann", Title: "Fog", Tracks: 3}, Cover: &model.Cover{Color: "#336699", Thumb: []byte{1}},
			Tracks: []model.TrackRow{track(1, "Harbour", "Ann", folk), track(2, "Mist", "Ann", folk), track(3, "Rain", "Ann", model.Tags{"GENRE": {"Folk"}, "MOOD": {"wet", "grey"}}),
				{Name: "04.flac", Problem: "no sound"}}},
		{Album: model.Album{Folder: "Mix/Sea <1>", Artist: "Various", Title: "Sea <1>", Tracks: 2},
			Tracks: []model.TrackRow{track(1, "Tide", "Bo", nil), track(2, "Wave", "Cy", nil)}},
	}); err != nil {
		t.Fatal(err)
	}

	store := repos.NewBooks(d, "novels")
	for i, title := range []string{"Tide", "Alone", "Ebb", "Flood"} {
		book := model.BookEntry{Folder: "Bo/" + title, Format: "m4b", Audio: 1, Book: model.Book{Title: title, Authors: []string{"Bo"}}}
		if title != "Alone" {
			book.Series = []model.BookSeries{{Name: "Water", Part: fmt.Sprint(9 - i)}}
		}
		for n := range 8 + i { // Ebb has 10, Alone 9
			book.Chapters = append(book.Chapters, model.Chapter{Title: fmt.Sprintf("Part %d", n+1)})
		}
		if err := store.Put(book); err != nil {
			t.Fatal(err)
		}
	}
	keep(t, bookFolders, d, map[string]files.Folders{"novels": testkit.Folders(t)})
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
}

// holds gets a page and checks what it holds, "!" before what it must not.
func holds(t *testing.T, server *httptest.Server, path string, wants ...string) string {
	t.Helper()
	_, body := get(t, server, path, "de")
	for _, want := range wants {
		text, not := strings.CutPrefix(want, "!")
		if strings.Contains(body, text) == not {
			t.Errorf("%s: %q wrong in\n%s", path, want, body)
		}
	}
	return body
}

const (
	ownSort   = `<noscript><button class="btn btn-outline btn-sm">Zeigen</button></noscript>`
	sortForm  = `<form class="btn-row" data-now`
	nowScript = `src="/static/sofort.js?`
)

// A choice in a form works at once; the button is for browsers without scripts.
func TestSortAtOnce(t *testing.T) {
	server := collection(t)
	for _, path := range []string{"/bibliothek", "/hoerbuecher/novels", "/album/Ann/Fog?reiter=texte"} {
		holds(t, server, path, ownSort, sortForm, nowScript)
	}
}

// The way from the list back to the covers keeps the choice: the form once
// sent "list" along with the button for covers.
func TestWallLooks(t *testing.T) {
	server := collection(t)
	body := holds(t, server, "/bibliothek?ansicht=liste&q=fog&sortierung=year",
		`<a href="?q=fog&amp;sortierung=year">Cover</a>`, `aria-current="true">Liste</a>`,
		`<span class="cover-art is-row"`)
	if n := strings.Count(body, `class="cover-art is-row"`); n != 1 {
		t.Errorf("%d small covers for one album", n)
	}
	holds(t, server, "/bibliothek", `aria-current="true">Cover</a>`, `<a href="?ansicht=liste">Liste</a>`,
		`<span class="cover-title" aria-hidden="true">Sea &lt;1&gt;</span>`, `!aria-hidden="true">Fog</span>`, "!is-missing")
	holds(t, server, "/bibliothek?q=nobody&texte=synced", `href="/bibliothek">Filter zurücksetzen</a>`)
}

// The head leads to the tags, and only a sampler names each track's artist.
func TestAlbumHead(t *testing.T) {
	server := collection(t)
	const artist = "<th>Künstler</th>"
	head, _, _ := strings.Cut(holds(t, server, "/album/Ann/Fog", "!"+artist), "</header>")
	if !strings.Contains(head, `href="/tags/Ann/Fog"`) {
		t.Errorf("the head does not lead to the tags:\n%s", head)
	}
	holds(t, server, "/album/Mix/Sea%20%3C1%3E", artist, "<td>Bo</td>", "<td>Cy</td>")
}

// What all tracks share is told once, the rest per track, and nothing is lost.
func TestAlbumTags(t *testing.T) {
	server := collection(t)
	body := holds(t, server, "/album/Ann/Fog?reiter=tags", "Ganzes Album", "<code>MOOD</code>", "wet; grey", "1 · Harbour", "04.flac", "nicht lesbar", "!<select")
	for text, want := range map[string]int{"<code>GENRE</code>": 1, "<code>ALBUM</code>": 1, "<code>ARTIST</code>": 1, "<code>TITLE</code>": 3, "<code>MOOD</code>": 1, "wet; grey": 1} {
		if n := strings.Count(body, text); n != want {
			t.Errorf("%s: %d times, want %d", text, n, want)
		}
	}
	if whole, _, _ := strings.Cut(body, "1 · Harbour"); !strings.Contains(whole, "GENRE") || strings.Contains(whole, "MOOD") {
		t.Errorf("the album has other tags than its tracks share:\n%s", whole)
	}
}

// By series the volumes stand together in their order, and the books of none
// are there too.
func TestBooksBySeries(t *testing.T) {
	server := collection(t)
	holds(t, server, "/hoerbuecher/novels", `<a href="?ansicht=reihe">Nach Reihe</a>`, "has-two-lines", `<span class="cover-title" aria-hidden="true">Alone</span>`)
	body := holds(t, server, "/hoerbuecher/novels?ansicht=reihe", "Water", "3 Bände", "<small>Teil 6 · Bo</small>", "Ohne Reihe", `aria-current="true">Nach Reihe</a>`, `name="ansicht" value="reihe"`)
	titles := []string{}
	for _, m := range regexp.MustCompile(`<b>(\w+)</b>`).FindAllStringSubmatch(body, -1) {
		titles = append(titles, m[1])
	}
	if got := strings.Join(titles, " "); got != "Flood Ebb Tide Alone" {
		t.Errorf("order: %s", got)
	}
	holds(t, server, "/hoerbuecher/novels?ansicht=reihe&q=nobody", "Kein Buch passt")
	holds(t, server, "/hoerbuecher/novels?ansicht=reihe&seite=99999999999999999", "Water")
}

// A book leads to its hints and the other volumes; many chapters are folded.
func TestBookAround(t *testing.T) {
	server := collection(t)
	const folded = "<summary>10 Kapitel</summary>"
	body := holds(t, server, "/hoerbuecher/novels/buch/Bo/Ebb", folded, "Part 10", "Weitere Bände",
		`href="/hoerbuecher/novels/wartung?art=book.asin#liste">Ohne Audible-Nummer</a>`,
		`href="/hoerbuecher/novels/buch/Bo/Tide"`, `href="/hoerbuecher/novels/buch/Bo/Flood"`, `!href="/hoerbuecher/novels/buch/Bo/Ebb"`, "!buch/Bo/Alone")
	for _, link := range regexp.MustCompile(`wartung\?art=[a-z.]+`).FindAllString(body, -1) {
		holds(t, server, "/hoerbuecher/novels/"+link, "Ebb")
	}
	holds(t, server, "/hoerbuecher/novels/buch/Bo/Alone", "Part 9", "!Kapitel</summary>", "!Weitere Bände")
}

// A search that finds part of a series still says how long the series is.
func TestSeriesSearched(t *testing.T) {
	server := collection(t)
	holds(t, server, "/hoerbuecher/novels?ansicht=reihe&q=ebb", "Water · 1 von 3 Bänden")
	holds(t, server, "/hoerbuecher/novels?ansicht=reihe", "Water · 3 Bände", "!von 3")
}

// albumOf serves one album with these tracks.
func albumOf(t *testing.T, artist string, tracks ...model.TrackRow) *httptest.Server {
	t.Helper()
	d := testkit.Database(t)
	entry := model.Entry{Album: model.Album{Folder: "Ann/Fog", Artist: artist, Title: "Fog", Tracks: len(tracks)}, Tracks: tracks}
	if err := repos.NewAlbums(d).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	return serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t)))
}

// The tags of each track stand under a name that tells it apart: with its disc
// when there are several, by its file without a title.
func TestAlbumTagNames(t *testing.T) {
	first, second, bare := track(1, "Intro", "Ann", nil), track(1, "Intro", "Ann", model.Tags{"MOOD": {"wet"}}), track(0, "", "Ann", model.Tags{"MOOD": {"dry"}})
	first.Disc, first.Tags["MOOD"] = 1, []string{"calm"}
	second.Disc, second.Name = 2, "201.flac"
	bare.Disc, bare.Name = 2, "hidden.flac"
	holds(t, albumOf(t, "Ann", first, second, bare), "/album/Ann/Fog?reiter=tags",
		"<summary>1.1 · Intro</summary>", "<summary>2.1 · Intro</summary>", "<summary>hidden.flac</summary>", "!<summary>0 · ")
}

// Two values and one that reads the same are not shared: told as in the preview.
func TestAlbumTagValues(t *testing.T) {
	two, one := track(1, "One", "Ann", model.Tags{"GENRE": {"a", "b"}}), track(2, "Two", "Ann", model.Tags{"GENRE": {"a; b"}})
	body := holds(t, albumOf(t, "Ann", two, one), "/album/Ann/Fog?reiter=tags",
		`a; b <span class="sub">(2 Werte)</span>`, `a; b <span class="sub">(1 Wert)</span>`)
	if whole, _, _ := strings.Cut(body, "1 · One"); strings.Contains(whole, "GENRE") {
		t.Errorf("the genres count as shared:\n%s", whole)
	}
}

// Without an album artist the tracks are compared with each other.
func TestAlbumArtistless(t *testing.T) {
	const column = "<th>Künstler</th>"
	holds(t, albumOf(t, "", track(1, "One", "Ann", nil), track(2, "Two", "Ann", nil)), "/album/Ann/Fog", "!"+column)
	holds(t, albumOf(t, "", track(1, "One", "Ann", nil), track(2, "Two", "Bo", nil)), "/album/Ann/Fog", column)
}

// On a phone each row of the form shows its file and what each field is.
func TestEditFormNarrow(t *testing.T) {
	server, in, _ := editServer(t)
	watching(t, in)
	until(t, queues[in].Serving)
	holds(t, server, editPath, `<td data-label="Nr.">`, `<td data-label="Titel">`, `<td class="edit-file">1.flac</td>`)
	if _, css := get(t, server, "/static/kontor.css", "de"); !strings.Contains(css, "content:attr(data-label)") || strings.Contains(css, ".edit-file:not([data-broken])") {
		t.Error("the style hides the file or the label of a field")
	}
}

// Switching between covers and list takes along what is typed but not sent. No
// runner for scripts here: the test holds that the script sees to the links.
func TestLooksKeepText(t *testing.T) {
	server := collection(t)
	holds(t, server, "/bibliothek", `type="search" name="q"`, `class="seg"`, nowScript)
	holds(t, server, "/static/sofort.js", `.seg a`, `searchParams.set(typed.name, typed.value)`)
}

// On a phone the filters fold behind a button that says how many are set.
func TestFiltersFold(t *testing.T) {
	server := site(t)

	_, body := get(t, server, "/bibliothek", "de")
	for _, want := range []string{`<aside class="filter-side facets" id="filter">`,
		`aria-controls="filter" aria-expanded="false">Filter</button>`, "/static/kante/shrippen.js", "data-own-lang"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q", want)
		}
	}

	_, body = get(t, server, "/bibliothek?jahrzehnt=1990&qualitaet=lossless", "de")
	if want := `aria-expanded="false">Filter (2)</button>`; !strings.Contains(body, want) {
		t.Errorf("no %q", want)
	}
}

// Each CD of an album has a head of its own, with its name if it has one; the
// tracks keep the number they have on it. An album of one CD needs none.
func TestAlbumDiscs(t *testing.T) {
	first, second := track(1, "Tide", "Ann", nil), track(1, "Ebb", "Ann", model.Tags{model.TagDiscSubtitle: {"Low <Water>"}})
	first.Disc, second.Disc, second.Name = 1, 2, "201.flac"
	for _, page := range []string{"/album/Ann/Fog", "/liedtexte/Ann/Fog"} {
		body := holds(t, albumOf(t, "Ann", first, second), page, "CD 1</td>", "CD 2 · Low &lt;Water&gt;</td>", "!2.1")
		inOrder(t, body, "CD 1</td>", "Tide", "CD 2 ·", "Ebb")
		holds(t, albumOf(t, "Ann", first), page, "Tide", "!CD 1")
	}
}

// A file Kontor cannot read is of no known disc: it stands above the first one,
// which keeps its name. So does a disc of which only a later track names it.
func TestAlbumDiscsUnread(t *testing.T) {
	broken := model.TrackRow{Name: "205.flac", Problem: "unreadable"}
	first, named, last := track(1, "Tide", "Ann", nil), track(2, "Foam", "Ann", model.Tags{model.TagDiscSubtitle: {"Low Water"}}), track(1, "Ebb", "Ann", nil)
	first.Disc, named.Disc, last.Disc, named.Name, last.Name = 1, 1, 2, "102.flac", "201.flac"
	for _, page := range []string{"/album/Ann/Fog", "/liedtexte/Ann/Fog"} {
		body := holds(t, albumOf(t, "Ann", broken, first, named, last), page, "CD 1 · Low Water</td>")
		inOrder(t, body, "205.flac", "CD 1 ·", "Tide", "CD 2</td>", "Ebb")
	}
}

// The type of an album is said as a reader would, not as the tag has it.
func TestAlbumType(t *testing.T) {
	for tag, want := range map[string]string{"album": "Album ·", "album; live": "Album · Live ·", "ep": "EP ·", "odd <one>": "odd &lt;one&gt; ·"} {
		if got := kindOf(t, tag); !strings.Contains(got, want) {
			t.Errorf("%q: no %q", tag, want)
		}
	}
}

// kindOf is the page of an album whose tags name this type.
func kindOf(t *testing.T, tag string) string {
	t.Helper()
	d := testkit.Database(t)
	entry := model.Entry{Album: model.Album{Folder: "Ann/Fog", Title: "Fog", Type: tag}, Tracks: []model.TrackRow{track(1, "Tide", "Ann", nil)}}
	if err := repos.NewAlbums(d).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	_, body := get(t, serve(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), testkit.Folders(t), rules(t))), "/album/Ann/Fog", "de")
	return body
}
