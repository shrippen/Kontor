package web_test

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// fullLibrary is as many albums as the owner's library has.
const fullLibrary = 7000

// The form of the sure texts holds every album of a full library: the fields
// of one, sent for each of 7,000.
func TestLyricsWriteSureAll(t *testing.T) {
	const at, write = "/auswahl/liedtexte", "/auswahl/liedtexte/schreiben"
	server, _ := lyricsSite(t, bare+"Wind")
	post(t, server, "/auswahl", url.Values{"album": {bare + "Wind"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, searched(t, server, write))

	one := sentBy(page(t, server, at), write)
	all := url.Values{}
	for i := range fullLibrary {
		// A long Japanese folder name, nine bytes a letter in a form.
		folder := fmt.Sprintf("%s/%04d", strings.Repeat("あ", 80), i)
		for name, values := range one {
			for _, value := range values {
				all.Add(strings.ReplaceAll(name, bare+"Wind", folder), strings.ReplaceAll(value, bare+"Wind", folder))
			}
		}
	}
	if code := post(t, server, write, all, "same-origin"); code != http.StatusSeeOther {
		t.Errorf("write: %d", code)
	}
}

// "Angehakte schreiben" takes a big album with long Japanese file names.
func TestLyricsWriteBigAlbum(t *testing.T) {
	server, _ := lyricsSite(t)
	ticked := url.Values{}
	for i := range 250 {
		name := fmt.Sprintf("%03d %s.flac", i, strings.Repeat("あ", 40))
		ticked.Add("ja", name)
		ticked.Set("s."+name, strings.Repeat("0", 64))
	}
	if code := post(t, server, "/liedtexte-schreiben/Ann/Sea", ticked, "same-origin"); code != http.StatusSeeOther {
		t.Errorf("write: %d", code)
	}
}

// Albums whose .txt stay do not hide those behind them: the page has further
// ones.
func TestLyricsPlainPages(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	var entries []model.Entry
	for i := range 51 {
		entry := model.Entry{Plain: model.Plain{Spare: 1}, Others: []model.File{{Name: "01.txt"}, {Name: "01.lrc"}},
			Lyrics: []model.LyricFile{{Name: "01.lrc"}, {Name: "01.txt", Text: "words", Clear: true}}, Tracks: []model.TrackRow{{Name: "01.flac"}}}
		entry.Album.Folder, entry.Album.Title = fmt.Sprintf("Ann/%02d", i), "Sea"
		entries = append(entries, entry)
	}
	if err := repos.NewAlbums(d).Put(entries); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	const lastAlbum = `href="/album/Ann/50"`
	first := page(t, server, "/wartung/liedtexte")
	if strings.Contains(first, lastAlbum) || !strings.Contains(first, `href="?seite=1"`) {
		t.Errorf("the first page:\n%s", first)
	}
	if second := page(t, server, "/wartung/liedtexte?seite=1"); !strings.Contains(second, lastAlbum) {
		t.Errorf("the second page:\n%s", second)
	}
}
