package web_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"kontor/internal/model"
	"kontor/internal/repos"
	"kontor/internal/services/library"
	"kontor/internal/testkit"
)

// hidden are the fields a form sends back unseen.
var hidden = regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)">`)

func sentBy(body, action string) url.Values {
	out := url.Values{}
	_, rest, found := strings.Cut(body, `action="`+action+`">`)
	if !found {
		return out
	}
	form, _, _ := strings.Cut(rest, "</form>")
	for _, field := range hidden.FindAllStringSubmatch(form, -1) {
		out.Add(field[1], field[2])
	}
	return out
}

// searched says whether the search of many is over and its page shows want.
func searched(t *testing.T, server *httptest.Server, want string) func() bool {
	return func() bool {
		body := page(t, server, "/auswahl/liedtexte")
		return !strings.Contains(body, "/liedtexte/stopp") && strings.Contains(body, want)
	}
}

// "N sichere Texte schreiben" writes what the page counted, not what was found
// since.
func TestLyricsWriteSureSeen(t *testing.T) {
	const at, write = "/auswahl/liedtexte", "/auswahl/liedtexte/schreiben"
	server, dir := lyricsSite(t, bare+"Wind", bare+"Night")
	post(t, server, "/auswahl", url.Values{"album": {bare + "Wind"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, searched(t, server, "1 sicheren Text schreiben"))
	seen := sentBy(page(t, server, at), write)

	post(t, server, "/auswahl", url.Values{"album": {bare + "Night"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, searched(t, server, "2 sichere Texte schreiben"))

	if code := post(t, server, write, seen, "same-origin"); code != http.StatusSeeOther {
		t.Fatalf("write: %d", code)
	}
	until(t, func() bool {
		return strings.Contains(page(t, server, "/durchgang"), "Geschrieben: ")
	})
	music := filepath.Join(dir, "..", "..")
	fileIs(t, filepath.Join(music, bare+"Wind", "Harbour.lrc"), "[00:01.00]sure words")
	if _, err := os.Stat(filepath.Join(music, bare+"Night", "Harbour.lrc")); !os.IsNotExist(err) {
		t.Errorf("a text the page did not count was written: %v", err)
	}
}

// While a search goes on the count grows: no button to write.
func TestLyricsWriteSureWaiting(t *testing.T) {
	const at, write = "/auswahl/liedtexte", "/auswahl/liedtexte/schreiben"
	server, _ := lyricsSite(t, bare+"Wind", bare+"Slow")
	post(t, server, "/auswahl", url.Values{"album": {bare + "Wind"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	until(t, searched(t, server, write))

	post(t, server, "/auswahl", url.Values{"album": {bare + "Slow"}, "wie": {"dazu"}}, "same-origin")
	post(t, server, at, url.Values{}, "same-origin")
	body := page(t, server, at)
	if strings.Contains(body, write) {
		t.Errorf("offered during a search:\n%s", body)
	}
	// It stops at once, also within an album.
	if !strings.Contains(body, ">Abbrechen</button>") {
		t.Errorf("the stop button:\n%s", body)
	}
	post(t, server, "/auswahl/liedtexte/stopp", url.Values{}, "same-origin")
}

// The page of the .txt says why one stays, and does not tick its album.
func TestLyricsPlainKept(t *testing.T) {
	d, folders := testkit.Database(t), testkit.Folders(t)
	entry := model.Entry{Plain: model.Plain{Spare: 1}, Others: []model.File{{Name: "01.txt"}, {Name: "01.lrc"}},
		Lyrics: []model.LyricFile{{Name: "01.lrc"}, {Name: "01.txt", Text: "words", Clear: true}}, Tracks: []model.TrackRow{{Name: "01.flac"}}}
	entry.Album.Folder, entry.Album.Title = "Ann/Sea", "Sea"
	if err := repos.NewAlbums(d).Put([]model.Entry{entry}); err != nil {
		t.Fatal(err)
	}
	server, _ := serveInbox(t, d, library.New(repos.NewAlbums(d), repos.NewMark(d), folders, rules(t)), folders, nil)

	body := page(t, server, "/wartung/liedtexte")
	if !strings.Contains(body, "bleibt: 01.lrc ohne lesbaren Text") || strings.Contains(body, `name="s.Ann/Sea"`) {
		t.Errorf("the list:\n%s", body)
	}
}
