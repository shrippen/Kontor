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
	bookFolders[d] = map[string]files.Folders{"novels": testkit.Folders(t)}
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
	nowScript = `src="/static/sofort.js"`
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
		`href="/hoerbuecher/novels/wartung?art=book.asin#liste">Ohne ASIN</a>`,
		`href="/hoerbuecher/novels/buch/Bo/Tide"`, `href="/hoerbuecher/novels/buch/Bo/Flood"`, `!href="/hoerbuecher/novels/buch/Bo/Ebb"`, "!buch/Bo/Alone")
	for _, link := range regexp.MustCompile(`wartung\?art=[a-z.]+`).FindAllString(body, -1) {
		holds(t, server, "/hoerbuecher/novels/"+link, "Ebb")
	}
	holds(t, server, "/hoerbuecher/novels/buch/Bo/Alone", "Part 9", "!Kapitel</summary>", "!Weitere Bände")
}
